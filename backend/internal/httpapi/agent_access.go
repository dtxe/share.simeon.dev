package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"share/backend/internal/store"
)

// References contain neither the pasted link nor the personal token. The
// database is authoritative even when a reference has not expired locally.
type agentAccess struct {
	OwnerID, TokenID, TabID, Binding string
	IP, ReplayUploadID               string
	Access                           string
	AllowDelete                      bool
	expires, deadline                time.Time
}

type agentRefs struct {
	mu    sync.Mutex
	byRef map[string]agentAccess
}

func (a *agentAccess) touch(now time.Time) {
	a.expires = now.Add(30 * time.Minute)
	if !a.deadline.IsZero() && a.deadline.Before(a.expires) {
		a.expires = a.deadline
	}
}

func (r *agentRefs) issue(a agentAccess, result map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.byRef == nil {
		r.byRef = make(map[string]agentAccess)
	}
	if len(r.byRef) >= 8192 {
		var oldest string
		for k, v := range r.byRef {
			if !now.Before(v.expires) {
				delete(r.byRef, k)
				continue
			}
			if oldest == "" || v.expires.Before(r.byRef[oldest].expires) {
				oldest = k
			}
		}
		if len(r.byRef) >= 8192 {
			delete(r.byRef, oldest)
		}
	}
	name, prefix := "accountRef", "ar_"
	if a.TabID != "" {
		name, prefix = "tabRef", "tr_"
	}
	var key [24]byte
	rand.Read(key[:])
	ref := prefix + base64.RawURLEncoding.EncodeToString(key[:])
	a.touch(now)
	r.byRef[ref] = a
	result[name] = ref
	result["expiresAt"] = a.expires.UTC()
	result["uploadOptions"] = map[string]any{"maxBytes": 10 << 20, "formats": []string{"jpeg", "png", "webp", "heic", "heif", "avif"}}
}

func (r *agentRefs) lookup(ref string) (agentAccess, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.byRef[ref]
	now := time.Now()
	if !ok || !now.Before(a.expires) {
		delete(r.byRef, ref)
		return agentAccess{}, errAgentAccess
	}
	a.touch(now)
	r.byRef[ref] = a
	return a, nil
}

func agentBinding(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

var errAgentAccess = agentError(401, "access_unavailable", "Open the Tab or account again with valid access.")

func (s *Server) openAgentTab(ctx context.Context, body []byte) (any, error) {
	var in struct {
		EditURL      string `json:"editUrl"`
		IncludeGuide bool   `json:"includeGuide"`
	}
	if err := agentDecode(body, &in); err != nil {
		return nil, err
	}
	prefix := strings.TrimRight(s.Cfg.PublicBaseURL, "/") + "/edit/"
	token, ok := strings.CutPrefix(strings.TrimSpace(in.EditURL), prefix)
	if !ok || len(token) != 46 || !strings.HasPrefix(token, "te_") || strings.ContainsAny(token, "\r\n") {
		return nil, agentError(400, "edit_link_required", "Copy the root link from Share Tab → Can edit.")
	}
	if _, err := base64.RawURLEncoding.DecodeString(token[3:]); err != nil {
		return nil, errAgentAccess
	}
	a := agentAccess{Binding: agentBinding(token), Access: "manage"}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT id::text,owner_user_id::text FROM tabs WHERE edit_token=$1 FOR SHARE`, token).Scan(&a.TabID, &a.OwnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errAgentAccess
	}
	if err != nil {
		return nil, err
	}
	ctx = store.WithTabGuest(ctx, store.TabGuest{TabID: a.TabID, OwnerID: a.OwnerID, Token: token})
	res, err := s.agentEdit(ctx, tx, a, "get_tab", []byte("{}"))
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	snapshot, ok := res.(map[string]any)
	if !ok {
		return nil, errors.New("missing tab summary")
	}
	s.agents.issue(a, snapshot)
	if in.IncludeGuide {
		snapshot["guide"] = s.agentInstructions()
	}
	return snapshot, nil
}

func (s *Server) openAgentAccount(ctx context.Context, token string, body []byte) (any, error) {
	var in struct {
		IncludeGuide bool `json:"includeGuide"`
	}
	if err := agentDecode(body, &in); err != nil {
		return nil, err
	}
	t, err := s.Store.AuthenticateAgentToken(ctx, token)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errAgentAccess
	}
	if err != nil {
		return nil, err
	}
	a := agentAccess{OwnerID: t.UserID, TokenID: t.ID, Binding: agentBinding(t.ID), Access: t.Access, AllowDelete: t.AllowDelete, deadline: t.ExpiresAt}
	result := map[string]any{"access": t.Access, "allowDelete": t.AllowDelete}
	s.agents.issue(a, result)
	if in.IncludeGuide {
		result["guide"] = s.agentInstructions()
	}
	return result, nil
}

// Reconstruct the original authority from a reference or durable job. A
// guest can never supply an owner token, even for the same user.
func (s *Server) restoreAgent(ctx context.Context, tx pgx.Tx, a agentAccess) (context.Context, error) {
	if !s.Cfg.AgentEnabled {
		return ctx, errAgentAccess
	}
	if a.TokenID != "" {
		t, err := store.LockAgentToken(ctx, tx, a.TokenID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return ctx, err
		}
		if err != nil || t.UserID != a.OwnerID || agentBinding(t.ID) != a.Binding || t.Access == "read" && a.Access != "read" || a.AllowDelete && !t.AllowDelete {
			return ctx, errAgentAccess
		}
		return ctx, nil
	}
	if a.TabID == "" {
		return ctx, errAgentAccess
	}
	var token string
	err := tx.QueryRow(ctx, `SELECT edit_token FROM tabs WHERE id=$1 AND owner_user_id=$2 AND edit_token IS NOT NULL FOR UPDATE`, a.TabID, a.OwnerID).Scan(&token)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ctx, err
	}
	if err != nil || agentBinding(token) != a.Binding {
		return ctx, errAgentAccess
	}
	return store.WithTabGuest(ctx, store.TabGuest{TabID: a.TabID, OwnerID: a.OwnerID, Token: token}), nil
}

func (s *Server) agentAllowCreate(ctx context.Context, ip string) error {
	if s.Cfg.RateLimitsEnabled {
		if ok, err := s.RL.AllowCreateSessionPerIP(ctx, ip); err == nil && !ok {
			return agentError(429, "creation_limit", "Too many bills. Try again later.")
		}
	}
	return nil
}

// Revocation is serialized by the held token lock, but the absolute expiry
// can elapse while waiting on a bill or request lock.
func checkAgentExpiry(ctx context.Context, tx pgx.Tx, a agentAccess) error {
	if a.TokenID == "" {
		return nil
	}
	if _, err := store.LockAgentToken(ctx, tx, a.TokenID); errors.Is(err, store.ErrNotFound) {
		return errAgentAccess
	} else {
		return err
	}
}
