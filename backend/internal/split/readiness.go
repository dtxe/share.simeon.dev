package split

// ReadyToShare rejects provisional allocations even when unassigned items cost
// zero. An entered zero total is valid; an absent total is not. Public links
// remain live views and must also label incompleteness after subsequent edits.
func (r Result) ReadyToShare(totalPaidCents *int64) bool {
	if totalPaidCents == nil || r.DishCount == 0 || len(r.People) == 0 || len(r.UnassignedDishIDs) > 0 {
		return false
	}
	var allocated int64
	for _, p := range r.People {
		allocated += p.OwedCents
	}
	return allocated == *totalPaidCents
}
