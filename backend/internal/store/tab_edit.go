package store

import "context"

// A guest never becomes the owner. Keep the additional restriction on the
// request, including through the receipt processing service.
type TabGuest struct {
	TabID, OwnerID, Token string
}

type guestKey struct{}

func WithTabGuest(ctx context.Context, guest TabGuest) context.Context {
	return context.WithValue(ctx, guestKey{}, guest)
}

func Guest(ctx context.Context) (TabGuest, bool) {
	g, ok := ctx.Value(guestKey{}).(TabGuest)
	return g, ok
}

func GuestToken(ctx context.Context) *string {
	if g, ok := Guest(ctx); ok {
		return &g.Token
	}
	return nil
}

// $1 is the resource, $2 the owner, $3 the optional edit token. Recheck
// membership and revocation in the actual statement, even after a slow scan.
const billAccess = `bill_sessions.owner_user_id = $2 AND ($3::text IS NULL OR EXISTS (
	SELECT 1 FROM tab_bills tb JOIN tabs t ON t.id = tb.tab_id
	WHERE tb.bill_id = bill_sessions.id AND t.owner_user_id = bill_sessions.owner_user_id
	AND t.edit_token = $3
))`
