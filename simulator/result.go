package simulator

// Result is the per-day outcome of a simulation run. All per-day
// slices are indexed by day from the start of the run. The review and learn
// counters count a card once per day, however many learning or relearning steps
// it takes that day.
type Result struct {
	// MemorizedCountPerDay estimates the number of memorized cards on each
	// day, as the sum of the cards' recall probabilities. It is a daily
	// level that can fall as well as rise; do not sum it.
	MemorizedCountPerDay []float64 `json:"MemorizedCountPerDay"`
	// ReviewCountPerDay counts review-card reviews per day.
	ReviewCountPerDay []uint64 `json:"ReviewCountPerDay"`
	// LearnCountPerDay counts new-card reviews per day.
	LearnCountPerDay []uint64 `json:"LearnCountPerDay"`
	// CostPerDay is the total cost charged to each day, in seconds, for new
	// and review cards.
	CostPerDay []float64 `json:"CostPerDay"`
	// CorrectCountPerDay counts correct review-card answers per day
	// (excluding learning cards).
	CorrectCountPerDay []uint64 `json:"CorrectCountPerDay"`
	// IntroducedCountPerDay is the cumulative number of cards introduced up
	// to and including each day; do not sum it. Pre-seeded cards that were
	// already introduced count from day 0.
	IntroducedCountPerDay []uint64 `json:"IntroducedCountPerDay"`
	// Cards is the final simulated card state.
	Cards []Card `json:"Cards"`
}

// SummaryResult totals a Result over the whole run.
// Memorized is the final day's memorized estimate, not a sum.
type SummaryResult struct {
	// Memorized is the memorized-card estimate on the final simulated day.
	Memorized float64 `json:"Memorized"`
	// ReviewCount is the total number of review-card reviews in the run.
	ReviewCount uint64 `json:"ReviewCount"`
	// LearnCount is the total number of new-card reviews in the run.
	LearnCount uint64 `json:"LearnCount"`
	// Cost is the total cost over the run, in seconds, for new and review
	// cards.
	Cost float64 `json:"Cost"`
	// Cards is the final simulated card state.
	Cards []Card `json:"Cards"`
}
