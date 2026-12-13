package links

// The longest a link may last. A congregation sets its normal links' hours, up
// to MaxNormalHours. Congregations give personal territory for up to about
// seven and a half months; past that, a link that leaked would go on opening
// its map long after anyone needed it.
const (
	MaxNormalHours  = 24
	MaxPersonalDays = 240
)
