package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"share/backend/internal/auth"
	"share/backend/internal/store"
)

//go:embed agent.md
var agentGuide string

type agentImage struct {
	Data []byte
	Kind string
}

type agentProblem struct {
	Status    int    `json:"-"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func (e *agentProblem) Error() string { return e.Code }
func agentError(status int, code, message string) error {
	return &agentProblem{status, code, message, status == 429 || status == 503}
}

func agentDecode(body []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if trimmed := bytes.TrimSpace(body); len(trimmed) == 0 || trimmed[0] != '{' || d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return agentError(400, "invalid_input", "Check the JSON object and field names.")
	}
	return nil
}

// encoding/json merges duplicate keys and accepts null for booleans. Reject
// ambiguous instructions before separating the request ID from a mutation.
func unambiguousInput(d *json.Decoder, depth int) bool {
	if depth > 16 {
		return false
	}
	tok, err := d.Token()
	if err != nil || tok == nil {
		return false
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			field, err := d.Token()
			name, ok := field.(string)
			if err != nil || !ok || name == "" || name[0] < 'a' || name[0] > 'z' {
				return false
			}
			folded := strings.ToLower(name)
			if seen[folded] || !unambiguousInput(d, depth+1) {
				return false
			}
			seen[folded] = true
		}
	case json.Delim('['):
		for d.More() {
			if !unambiguousInput(d, depth+1) {
				return false
			}
		}
	default:
		return true
	}
	_, err = d.Token()
	return err == nil
}

type agentOperation struct{ owner, write, receipt bool }

var agentOperations = map[string]agentOperation{
	"get_tab": {}, "get_bill": {},
	"edit_bill": {write: true}, "create_bill": {write: true}, "update_tab": {write: true}, "match_people": {write: true},
	"list_tabs": {owner: true}, "list_bills": {owner: true},
	"create_tab": {owner: true, write: true}, "update_tab_bills": {owner: true, write: true},
	"delete_bill": {owner: true, write: true}, "delete_tab": {owner: true, write: true},
	"get_receipt_image": {receipt: true}, "get_receipt_status": {receipt: true},
	"begin_receipt_upload": {write: true, receipt: true}, "attach_receipt": {write: true, receipt: true}, "scan_receipt": {write: true, receipt: true},
}

func (s *Server) agentInstructions() string {
	return strings.ReplaceAll(agentGuide, "https://share.simeon.dev", strings.TrimRight(s.Cfg.PublicBaseURL, "/"))
}

func (s *Server) agentRoutes(r chi.Router) {
	guide := s.agentInstructions()
	serveGuide := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.Cfg.AgentEnabled {
			http.NotFound(w, r)
			return
		}
		contentType := "text/markdown"
		if r.URL.Path == "/llms.txt" {
			contentType = "text/plain"
		}
		w.Header().Set("Content-Type", contentType+"; charset=utf-8")
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, guide)
		}
	}
	for _, path := range []string{"/agent.md", "/llms.txt"} {
		r.Get(path, serveGuide)
		r.Head(path, serveGuide)
	}
	r.Route("/api/agent/v1", func(ar chi.Router) {
		ar.Post("/{operation}", s.handleAgent)
	})
}

func (s *Server) handleAgent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	op := chi.URLParam(r, "operation")
	if !s.Cfg.AgentEnabled {
		http.NotFound(w, r)
		return
	}
	ip := auth.ClientIP(r, s.Cfg.TrustedProxy, s.Cfg.RealIPHeader)
	if s.Cfg.RateLimitsEnabled {
		if ok, err := s.RL.AllowGlobalPerIP(r.Context(), ip); err == nil && !ok {
			writeAgentError(w, agentError(429, "rate_limit", "Try again later."))
			return
		}
	}
	result, err := s.runAgent(r, op, ip)
	if err != nil {
		if errors.Is(err, errAgentAccess) && s.Cfg.RateLimitsEnabled {
			if ok, e := s.RL.AllowInvalidViewTokenPerIP(r.Context(), ip); e == nil && !ok {
				err = agentError(429, "rate_limit", "Try again later.")
			}
		}
		writeAgentError(w, err)
		return
	}
	if img, ok := result.(agentImage); ok {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Share-Receipt-Kind", img.Kind)
		_, _ = w.Write(img.Data)
		return
	}
	status := 200
	switch op {
	case "create_bill", "create_tab", "begin_receipt_upload":
		status = 201
	case "scan_receipt", "attach_receipt":
		if obj, ok := result.(map[string]any); ok && obj["scanId"] != nil && obj["scanId"] != "" {
			status = 202
		}
	}
	writeJSON(w, status, result)
}

func writeAgentError(w http.ResponseWriter, err error) {
	var problem *agentProblem
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &problem):
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, store.ErrNotFound):
		err = agentError(404, "not_found", "This resource is unavailable.")
	case errors.Is(err, store.ErrBillConflict), errors.Is(err, errTabConflict), errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01"):
		err = agentError(409, "conflict", "Read the current version and review the changes.")
	case errors.Is(err, store.ErrAssignment), errors.Is(err, errTabInvalid), errors.As(err, &pg) && pg.Code == "22P02":
		err = agentError(400, "invalid_input", "Check the supplied fields.")
	default:
		err = agentError(500, "internal_error", "Check the saved state before retrying.")
	}
	if problem == nil {
		problem = err.(*agentProblem)
	}
	writeJSON(w, problem.Status, problem)
}

func (s *Server) runAgent(r *http.Request, op, ip string) (any, error) {
	ctx := r.Context()
	if r.URL.RawQuery != "" || len(r.Header.Values("Origin")) > 1 || len(r.Header.Values("Authorization")) > 1 || len(r.Header.Values("Content-Type")) != 1 {
		return nil, agentError(400, "invalid_request", "Use a single content type, no query parameters and at most one bearer.")
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != strings.TrimRight(s.Cfg.PublicBaseURL, "/") {
		return nil, agentError(403, "invalid_origin", "Use the configured Share origin.")
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if op == "open_tab" {
		if len(r.Header.Values("Authorization")) != 0 {
			return nil, agentError(400, "mixed_access", "Use just the edit link.")
		}
	} else if !ok || token == "" || len(token) > 128 {
		return nil, errAgentAccess
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if op == "upload_receipt_file" {
		if err != nil || media != "application/octet-stream" {
			return nil, agentError(415, "unsupported_format", "Send the original image bytes as application/octet-stream.")
		}
		return s.agentUpload(r, token)
	}
	if err != nil || media != "application/json" {
		return nil, agentError(415, "expected_json", "Send application/json.")
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err != nil {
		return nil, agentError(413, "body_too_large", "Send a JSON object up to 1 MiB.")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if !utf8.Valid(body) || !unambiguousInput(decoder, 0) {
		return nil, agentError(400, "invalid_input", "Use camelCase JSON fields once each. Omit unused fields.")
	}
	switch op {
	case "open_tab":
		return s.openAgentTab(ctx, body)
	case "open_account":
		return s.openAgentAccount(ctx, token, body)
	}
	spec, ok := agentOperations[op]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	a, err := s.agents.lookup(token)
	if err != nil {
		return nil, err
	}
	a.IP = ip
	if spec.owner && a.TabID != "" || spec.write && a.Access != "manage" || strings.HasPrefix(op, "delete_") && !a.AllowDelete {
		return nil, agentError(403, "forbidden", "This action is outside the granted access.")
	}
	if a.TokenID != "" {
		if _, err := s.Store.LiveAgentToken(ctx, a.TokenID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, errAgentAccess
			}
			return nil, err
		}
	}
	if op == "get_receipt_image" {
		return s.agentPreview(ctx, a, body)
	}
	var opts pgx.TxOptions
	if !spec.write {
		opts.IsoLevel = pgx.RepeatableRead
	}
	tx, err := s.Pool.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if op == "attach_receipt" {
		// Owner History spans all Tabs. Lock before guest membership and duplicate checks.
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 9062))`, a.OwnerID); err != nil {
			return nil, err
		}
	}
	// Browser Tab edits acquire the owner before the Tab. Follow that
	// order for agent writes too, including a guest creating a new bill.
	if spec.write {
		if _, err = tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, a.OwnerID); err != nil {
			return nil, err
		}
	}
	ctx, err = s.restoreAgent(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	if spec.write {
		result, err := s.agentWrite(ctx, tx, a, op, body, spec)
		if err != nil {
			return nil, err
		}
		if err := checkAgentExpiry(ctx, tx, a); err != nil {
			return nil, err
		}
		return result, tx.Commit(ctx)
	}
	if spec.receipt {
		return s.agentReceipt(ctx, tx, a, op, body)
	}
	return s.agentEdit(ctx, tx, a, op, body)
}

// Serialize retries before reading their result. Revocation is checked first.
// Preview calls do not consume a request ID. No replay stores a capability.
func (s *Server) agentWrite(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte, spec agentOperation) (any, error) {
	var obj map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&obj) != nil || obj == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, agentError(400, "invalid_input", "Send one JSON object.")
	}
	if (op == "edit_bill" || strings.HasPrefix(op, "delete_")) && obj["dryRun"] == true {
		if _, ok := obj["requestId"]; ok {
			return nil, agentError(400, "preview_request_id", "Omit requestId when previewing.")
		}
		return s.agentEdit(ctx, tx, a, op, body)
	}
	rawID, _ := obj["requestId"].(string)
	id, err := uuid.Parse(rawID)
	if err != nil || id.String() != rawID || id.Version() != 4 || id.Variant() != uuid.RFC4122 {
		return nil, agentError(400, "request_id_required", "Use a new UUIDv4 requestId for each write.")
	}
	delete(obj, "requestId")
	body, err = json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(body)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,9063))`, a.Binding+op+id.String()); err != nil {
		return nil, err
	}
	var prior []byte
	var ids map[string]any
	err = tx.QueryRow(ctx, `SELECT body_hash,result_ids FROM agent_requests WHERE binding=$1 AND operation=$2 AND request_id=$3 AND expires_at>now()`, a.Binding, op, id).Scan(&prior, &ids)
	if err == nil {
		if !bytes.Equal(prior, hash[:]) {
			return nil, agentError(409, "request_id_reused", "Payload changed. Use a new requestId for a new write.")
		}
		switch op {
		case "attach_receipt":
			upload, _ := ids["uploadId"].(string)
			return receiptUploadStatus(ctx, tx, a, upload, nil)
		case "scan_receipt":
			scan, _ := ids["scanId"].(string)
			return receiptScanStatus(ctx, tx, a, scan)
		case "create_bill", "edit_bill":
			bill, _ := ids["billId"].(string)
			if err := checkDestination(ctx, tx, a, a.TabID, bill); err != nil {
				return nil, err
			}
		case "begin_receipt_upload":
			a.ReplayUploadID, _ = ids["uploadId"].(string)
			if a.ReplayUploadID == "" {
				return nil, pgx.ErrNoRows
			}
			return s.agentReceipt(ctx, tx, a, op, body)
		}
		// Return only previously issued IDs. Retrieve current data through
		// independently authorized reads, including after a membership change.
		ids["replayed"] = true
		return ids, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if op == "create_bill" {
		if err := s.agentAllowCreate(ctx, a.IP); err != nil {
			return nil, err
		}
	}
	var result any
	if spec.receipt {
		result, err = s.agentReceipt(ctx, tx, a, op, body)
	} else {
		result, err = s.agentEdit(ctx, tx, a, op, body)
	}
	if err != nil {
		return nil, err
	}
	ids = map[string]any{}
	if m, ok := result.(map[string]any); ok {
		for _, key := range []string{"tabId", "billId", "createdIds", "scanId", "uploadId", "deleted"} {
			if value, ok := m[key]; ok {
				ids[key] = value
			}
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO agent_requests (binding,operation,request_id,body_hash,result_ids) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT (binding,operation,request_id) DO UPDATE SET body_hash=excluded.body_hash,result_ids=excluded.result_ids,expires_at=excluded.expires_at WHERE agent_requests.expires_at<=now()`, a.Binding, op, id, hash[:], ids)
	return result, err
}
