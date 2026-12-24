package extraction

import (
	"math"
	"regexp"

	"share/backend/internal/llm"
)

// Match charge labels, including a trailing rate, without matching menu items
// like "Coffee" or "Tri Tip". The prompt handles less standardized wording.
var feeLabel = regexp.MustCompile(`(?i)\b(fees?|sur[- ]?charges?|service\s+charges?|(sf|san francisco|employee|health|healthcare|health care)\s+mandate)\b[\s\d.%()]*$`)

// ExcludeFees removes charges the model returned as purchases before either
// strategy checks the subtotal. A printed subtotal may already include fees.
func ExcludeFees(receipt *llm.ExtractedReceipt) {
	items := make([]llm.ExtractedItem, 0, len(receipt.Items))
	var fees []llm.ExtractedItem
	for _, item := range receipt.Items {
		if feeLabel.MatchString(item.Name) {
			fees = append(fees, item)
		} else {
			items = append(items, item)
		}
	}
	receipt.Items = items
	if receipt.FeesCents == 0 {
		receipt.FeesCents = SumItemsCents(fees)
	}
	// Only adjust a subtotal when the fees explain the discrepancy. Preserve
	// genuine mismatches for the feedback retry.
	if receipt.FeesCents > 0 && receipt.SubtotalCents >= receipt.FeesCents {
		withoutFees := receipt.SubtotalCents - receipt.FeesCents
		if SumItemsCents(items) == withoutFees {
			receipt.SubtotalCents = withoutFees
		}
	}
}

// SumItemsCents computes sum(item.PriceCents * item.Quantity), rounding to
// the nearest cent per item. Shared by CheckSubtotal and by strategies that
// need the actual computed figure, not just a match/no-match verdict (e.g.
// feedback's retry prompt quotes it back to the model).
func SumItemsCents(items []llm.ExtractedItem) int64 {
	var sum int64
	for _, it := range items {
		qty := it.Quantity
		if qty <= 0 {
			qty = 1
		}
		sum += int64(math.Round(float64(it.PriceCents) * qty))
	}
	return sum
}

// CheckSubtotal reports whether SumItemsCents(items) equals subtotalCents,
// within a 1-cent tolerance for multi-item rounding. Pure, no network —
// shared by every strategy that needs to know "does the receipt's printed
// math check out."
func CheckSubtotal(items []llm.ExtractedItem, subtotalCents int64) (matched bool, diffCents int64) {
	diff := SumItemsCents(items) - subtotalCents
	if diff < 0 {
		diff = -diff
	}
	return diff <= 1, diff
}
