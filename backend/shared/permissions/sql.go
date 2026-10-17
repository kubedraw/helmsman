// Package permissions keeps database authorization predicates consistent.
package permissions

// Predicate arguments are fixed SQL identifiers supplied by server code, never request values.
func Predicate(alias, actor string, write bool) string {
	owner := "(" + alias + ".team_id IS NULL AND " + alias + ".user_id=" + actor
	member := "EXISTS(SELECT 1 FROM team_members m WHERE m.team_id=" + alias + ".team_id AND m.user_id=" + actor
	if write {
		owner += " AND EXISTS(SELECT 1 FROM users u WHERE u.id=" + actor + " AND u.role IN ('editor','admin'))"
		member += " AND m.role IN ('owner','admin','editor')"
	}
	return "(" + owner + ") OR " + member + "))"
}
