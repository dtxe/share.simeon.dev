package store

import "context"

// RevokeShareToken invalidates all public URLs without requiring a complete
// bill or generating another link. Ownership remains part of the write itself.
func (s *Store) RevokeShareToken(ctx context.Context, sessionID, ownerUserID string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE bill_sessions SET share_token = NULL, view_token_hash = NULL, updated_at = now() WHERE id = $1 AND owner_user_id = $2`, sessionID, ownerUserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
