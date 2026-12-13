package api

// Rules are the offline economy numbers. The defaults follow the values the
// upstream data service documents for time attack (server-go/ECONOMY.md 2.2)
// so a run earns what the client's result panel expects; every value can be
// overridden by the host app.
type Rules struct {
	StartingCoupon int64
	StartingLucci  int64
	StartingKoin   int64

	FinishExp         int64 // every finished, valid run
	FinishLucci       int64
	RecordExp         int64 // extra for a new personal best on the track
	RecordLucci       int64
	DailyRewardedRuns int

	MinElapsedMs int64
	MaxElapsedMs int64

	// StarterCharacters, StarterPaints and StarterDyes are the accepted
	// onboarding choices (inventory item IDs).
	StarterCharacters []int
	StarterPaints     []int
	StarterDyes       []int
}

// DefaultRules returns the documented upstream defaults.
func DefaultRules() Rules {
	return Rules{
		StartingCoupon: 20_000, StartingLucci: 20_000, StartingKoin: 20_000,
		FinishExp: 10, FinishLucci: 20, RecordExp: 20, RecordLucci: 50,
		DailyRewardedRuns: 50,
		MinElapsedMs:      10_000, MaxElapsedMs: 3_600_000,
		StarterCharacters: []int{2, 3},
		StarterPaints:     []int{4, 5, 6, 7},
		StarterDyes:       []int{4, 5, 6, 7},
	}
}

// Inventory categories used by the starter kit (as the upstream client reads them).
const (
	categoryCharacter = 1
	categoryPaint     = 2
	categoryKart      = 3
	categoryDye       = 70
)

// LevelTable maps cumulative experience to levels: entry i is the total exp
// needed to leave level i+1. An empty table keeps every account at level 1.
// The real table is game data and is loaded at runtime from the user's own
// local copy; it is not shipped in this repository.
type LevelTable []int64

func (t LevelTable) progress(exp int64) (level int, levelExp int64, next *int64) {
	level = 1
	var floor int64
	for i, need := range t {
		if exp < need {
			n := need - floor
			return i + 1, exp - floor, &n
		}
		floor = need
		level = i + 2
	}
	if len(t) == 0 {
		return 1, exp, nil
	}
	return level, exp - floor, nil
}
