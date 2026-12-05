package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch61-go-game-dev-14"
)

func newWeather(cfg impl.WeatherConfig) *impl.WeatherFrontScheduler {
	return impl.NewWeatherFrontScheduler(cfg)
}

func validWeatherConfig() impl.WeatherConfig {
	return impl.WeatherConfig{
		TransitionFrames: 4,
		TailFrames:       4,
		FramesPerRegion:  8,
		MaxActiveRegions: 4,
	}
}

func mustRegion(t *testing.T, s *impl.WeatherFrontScheduler, regionID string, base impl.WeatherKind) {
	t.Helper()
	if err := s.AddRegion(regionID, base); err != nil {
		t.Fatalf("AddRegion(%q, %q) failed: %v", regionID, base, err)
	}
}

func mustStart(t *testing.T, s *impl.WeatherFrontScheduler, kind impl.WeatherKind, route []string) {
	t.Helper()
	if err := s.StartFront(kind, route); err != nil {
		t.Fatalf("StartFront(%q, %v) failed: %v", kind, route, err)
	}
}

func mustAdvanceWeather(t *testing.T, s *impl.WeatherFrontScheduler) impl.WeatherFrame {
	t.Helper()
	frame, err := s.Advance()
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	return frame
}

func mustRegionWeather(t *testing.T, s *impl.WeatherFrontScheduler, regionID string) impl.RegionWeather {
	t.Helper()
	view, ok := s.Region(regionID)
	if !ok {
		t.Fatalf("Region(%q) reported a missing region", regionID)
	}
	return view
}

func weightOf(mods []impl.WeightedModifier, kind impl.WeatherKind) float64 {
	for _, mod := range mods {
		if mod.Kind == kind {
			return mod.Weight
		}
	}
	return 0
}

func closeEnough(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestAddRegionValidates(t *testing.T) {
	s := newWeather(validWeatherConfig())
	if err := s.AddRegion("", impl.WeatherClear); !errors.Is(err, impl.ErrInvalidRegion) {
		t.Fatalf("empty region error = %v, want ErrInvalidRegion", err)
	}
	if err := s.AddRegion("r1", impl.WeatherKind("snow")); !errors.Is(err, impl.ErrInvalidRegion) {
		t.Fatalf("unknown base weather error = %v, want ErrInvalidRegion", err)
	}
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherFog)
	if err := s.AddRegion("r1", impl.WeatherRain); !errors.Is(err, impl.ErrRegionExists) {
		t.Fatalf("duplicate region error = %v, want ErrRegionExists", err)
	}
	if _, ok := s.Region("r3"); ok {
		t.Fatal("Region reported a region that was never added")
	}
}

func TestModifierTable(t *testing.T) {
	s := newWeather(validWeatherConfig())
	cases := []struct {
		kind   impl.WeatherKind
		move   float64
		vision float64
	}{
		{impl.WeatherClear, 1, 1},
		{impl.WeatherRain, 0.85, 0.8},
		{impl.WeatherStorm, 0.7, 0.6},
		{impl.WeatherFog, 0.9, 0.5},
		{impl.WeatherHeat, 0.8, 0.9},
	}
	for _, tc := range cases {
		mod, ok := s.Modifier(tc.kind)
		if !ok || mod.Kind != tc.kind || !closeEnough(mod.MoveScale, tc.move) || !closeEnough(mod.VisionScale, tc.vision) {
			t.Fatalf("Modifier(%q) = %+v/%v, want %v/%v", tc.kind, mod, ok, tc.move, tc.vision)
		}
	}
	if _, ok := s.Modifier(impl.WeatherKind("snow")); ok {
		t.Fatal("Modifier reported an unknown weather kind")
	}
}

func TestStartFrontValidates(t *testing.T) {
	badCfg := impl.WeatherConfig{TransitionFrames: 0, TailFrames: 1, FramesPerRegion: 1, MaxActiveRegions: 1}
	bad := newWeather(badCfg)
	if err := bad.AddRegion("r1", impl.WeatherClear); err != nil {
		t.Fatalf("AddRegion on bad config failed: %v", err)
	}
	if err := bad.StartFront(impl.WeatherRain, []string{"r1"}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid config front error = %v, want ErrInvalidConfig", err)
	}
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherClear)
	mustRegion(t, s, "r3", impl.WeatherClear)
	if err := s.StartFront(impl.WeatherRain, nil); !errors.Is(err, impl.ErrInvalidFront) {
		t.Fatalf("empty route error = %v, want ErrInvalidFront", err)
	}
	if err := s.StartFront(impl.WeatherRain, []string{"r1", "r9"}); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown route region error = %v, want ErrRegionNotFound", err)
	}
	if err := s.StartFront(impl.WeatherKind("snow"), []string{"r1"}); !errors.Is(err, impl.ErrInvalidFront) {
		t.Fatalf("unknown front kind error = %v, want ErrInvalidFront", err)
	}
	if err := s.StartFront(impl.WeatherRain, []string{"r1", "r2", "r3", "r1", "r2"}); !errors.Is(err, impl.ErrRegionLimit) {
		t.Fatalf("long route error = %v, want ErrRegionLimit", err)
	}
	mustStart(t, s, impl.WeatherRain, []string{"r1", "r2"})
	if err := s.StartFront(impl.WeatherStorm, []string{"r1"}); !errors.Is(err, impl.ErrFrontActive) {
		t.Fatalf("second front error = %v, want ErrFrontActive", err)
	}
}

func TestInitialRegionsUseBaseWeather(t *testing.T) {
	s := newWeather(validWeatherConfig())
	if cfg := s.Config(); cfg.TransitionFrames != 4 || cfg.TailFrames != 4 || cfg.FramesPerRegion != 8 || cfg.MaxActiveRegions != 4 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherFog)
	view := mustRegionWeather(t, s, "r1")
	if view.Base != impl.WeatherClear || len(view.Modifiers) != 1 {
		t.Fatalf("r1 view = %+v, want one clear modifier", view)
	}
	if got := weightOf(view.Modifiers, impl.WeatherClear); !closeEnough(got, 1) {
		t.Fatalf("r1 clear weight = %v, want 1", got)
	}
	fog := mustRegionWeather(t, s, "r2")
	if fog.Base != impl.WeatherFog || len(fog.Modifiers) != 1 || !closeEnough(weightOf(fog.Modifiers, impl.WeatherFog), 1) {
		t.Fatalf("r2 view = %+v, want one full fog modifier", fog)
	}
	stats := s.Stats()
	if stats.Regions != 2 || stats.Frame != 0 || stats.Active || stats.OverlapRegions != 0 || stats.ModifierCount != 2 {
		t.Fatalf("initial stats = %+v, want two idle regions", stats)
	}
	if _, ok := s.Front(); ok {
		t.Fatal("Front reported a front before any was started")
	}
}

func TestFrontAdvancesOneFramePerCall(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1", "r2"})
	front, ok := s.Front()
	if !ok || front.Kind != impl.WeatherRain || front.Elapsed != 0 || front.Position != 0 || !front.Active {
		t.Fatalf("started front = %+v/%v, want rain at elapsed 0", front, ok)
	}
	first := mustAdvanceWeather(t, s)
	if first.Frame != 1 || first.Front.Elapsed != 1 || first.Front.Position != 0 || !first.Front.Active {
		t.Fatalf("first frame = %+v, want elapsed 1 in the first region", first)
	}
	second := mustAdvanceWeather(t, s)
	if second.Frame != 2 || second.Front.Elapsed != 2 {
		t.Fatalf("second frame = %+v, want elapsed 2", second)
	}
}

func TestTransitionWeightRamps(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1"})
	mustAdvanceWeather(t, s)
	mustAdvanceWeather(t, s)
	view := mustRegionWeather(t, s, "r1")
	if len(view.Modifiers) != 2 {
		t.Fatalf("transition modifiers = %+v, want two layers", view.Modifiers)
	}
	rain := weightOf(view.Modifiers, impl.WeatherRain)
	clear := weightOf(view.Modifiers, impl.WeatherClear)
	if !closeEnough(rain, 0.5) || !closeEnough(clear, 0.5) {
		t.Fatalf("transition weights = rain %v clear %v, want 0.5/0.5", rain, clear)
	}
	if !closeEnough(rain+clear, 1) {
		t.Fatalf("transition weight sum = %v, want 1", rain+clear)
	}
	stats := s.Stats()
	if stats.OverlapRegions != 1 || stats.ModifierCount != 2 {
		t.Fatalf("transition stats = %+v, want one overlap region with two modifiers", stats)
	}
}

func TestTransitionReachesFullCoverage(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1"})
	for i := 0; i < 4; i++ {
		mustAdvanceWeather(t, s)
	}
	view := mustRegionWeather(t, s, "r1")
	if len(view.Modifiers) != 1 || view.Modifiers[0].Kind != impl.WeatherRain {
		t.Fatalf("coverage modifiers = %+v, want only rain", view.Modifiers)
	}
	if got := weightOf(view.Modifiers, impl.WeatherRain); !closeEnough(got, 1) {
		t.Fatalf("rain weight = %v, want 1", got)
	}
	if stats := s.Stats(); stats.OverlapRegions != 0 {
		t.Fatalf("coverage stats = %+v, want no overlap region", stats)
	}
}

func TestSecondRegionWaitsForFront(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1", "r2"})
	for i := 0; i < 5; i++ {
		mustAdvanceWeather(t, s)
	}
	view := mustRegionWeather(t, s, "r2")
	if len(view.Modifiers) != 1 || view.Modifiers[0].Kind != impl.WeatherClear || !closeEnough(view.Modifiers[0].Weight, 1) {
		t.Fatalf("waiting region = %+v, want full base weather", view)
	}
}

func TestFrontMovesToSecondRegion(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1", "r2"})
	for i := 0; i < 9; i++ {
		mustAdvanceWeather(t, s)
	}
	front, ok := s.Front()
	if !ok || front.Position != 1 || front.Elapsed != 9 {
		t.Fatalf("front after nine frames = %+v/%v, want position 1 at elapsed 9", front, ok)
	}
	r1 := mustRegionWeather(t, s, "r1")
	if len(r1.Modifiers) != 2 {
		t.Fatalf("r1 tail modifiers = %+v, want two layers", r1.Modifiers)
	}
	if got := weightOf(r1.Modifiers, impl.WeatherRain); !closeEnough(got, 0.75) {
		t.Fatalf("r1 rain tail weight = %v, want 0.75", got)
	}
	if got := weightOf(r1.Modifiers, impl.WeatherClear); !closeEnough(got, 0.25) {
		t.Fatalf("r1 clear tail weight = %v, want 0.25", got)
	}
	r2 := mustRegionWeather(t, s, "r2")
	if len(r2.Modifiers) != 2 {
		t.Fatalf("r2 transition modifiers = %+v, want two layers", r2.Modifiers)
	}
	if got := weightOf(r2.Modifiers, impl.WeatherRain); !closeEnough(got, 0.25) {
		t.Fatalf("r2 rain weight = %v, want 0.25", got)
	}
	if got := weightOf(r2.Modifiers, impl.WeatherClear); !closeEnough(got, 0.75) {
		t.Fatalf("r2 clear weight = %v, want 0.75", got)
	}
}

func TestTailDecayReturnsToBase(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1", "r2"})
	for i := 0; i < 12; i++ {
		mustAdvanceWeather(t, s)
	}
	r1 := mustRegionWeather(t, s, "r1")
	if len(r1.Modifiers) != 1 || r1.Modifiers[0].Kind != impl.WeatherClear {
		t.Fatalf("r1 after tail = %+v, want only base weather", r1)
	}
	if got := weightOf(r1.Modifiers, impl.WeatherRain); got != 0 {
		t.Fatalf("r1 rain weight after tail = %v, want 0", got)
	}
	r2 := mustRegionWeather(t, s, "r2")
	if len(r2.Modifiers) != 1 || r2.Modifiers[0].Kind != impl.WeatherRain {
		t.Fatalf("r2 after arrival = %+v, want only rain", r2)
	}
}

func TestFrontEndsAfterRouteAndTail(t *testing.T) {
	cfg := impl.WeatherConfig{TransitionFrames: 2, TailFrames: 3, FramesPerRegion: 4, MaxActiveRegions: 2}
	s := newWeather(cfg)
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1"})
	for i := 0; i < 7; i++ {
		mustAdvanceWeather(t, s)
	}
	if stats := s.Stats(); stats.Active || stats.Frame != 7 {
		t.Fatalf("stats after route end = %+v, want frame 7 without an active front", stats)
	}
	if _, ok := s.Front(); ok {
		t.Fatal("Front still reports an active front after the tail")
	}
	view := mustRegionWeather(t, s, "r1")
	if len(view.Modifiers) != 1 || view.Modifiers[0].Kind != impl.WeatherClear {
		t.Fatalf("region after front end = %+v, want base weather", view)
	}
	if _, err := s.Advance(); !errors.Is(err, impl.ErrNoFront) {
		t.Fatalf("advance after front end error = %v, want ErrNoFront", err)
	}
}

func TestAdvanceWithoutFrontErrors(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	if _, err := s.Advance(); !errors.Is(err, impl.ErrNoFront) {
		t.Fatalf("advance without front error = %v, want ErrNoFront", err)
	}
}

func TestResetReturnsToBase(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1"})
	mustAdvanceWeather(t, s)
	mustAdvanceWeather(t, s)
	mustAdvanceWeather(t, s)
	if err := s.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	stats := s.Stats()
	if stats.Frame != 0 || stats.Active || stats.OverlapRegions != 0 {
		t.Fatalf("stats after reset = %+v, want an idle frame-0 scheduler", stats)
	}
	view := mustRegionWeather(t, s, "r1")
	if len(view.Modifiers) != 1 || view.Modifiers[0].Kind != impl.WeatherClear {
		t.Fatalf("region after reset = %+v, want base weather", view)
	}
	mustStart(t, s, impl.WeatherRain, []string{"r1"})
}

func TestSnapshotRestorePreservesWeather(t *testing.T) {
	cfg := validWeatherConfig()
	s := newWeather(cfg)
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustRegion(t, s, "r2", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1", "r2"})
	mustAdvanceWeather(t, s)
	mustAdvanceWeather(t, s)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWeather(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	want := mustRegionWeather(t, s, "r1")
	got := mustRegionWeather(t, restored, "r1")
	if len(got.Modifiers) != len(want.Modifiers) {
		t.Fatalf("restored modifiers = %+v, want %+v", got.Modifiers, want.Modifiers)
	}
	for i := range want.Modifiers {
		if got.Modifiers[i].Kind != want.Modifiers[i].Kind || !closeEnough(got.Modifiers[i].Weight, want.Modifiers[i].Weight) {
			t.Fatalf("restored modifier %d = %+v, want %+v", i, got.Modifiers[i], want.Modifiers[i])
		}
	}
	for i := 0; i < 2; i++ {
		mustAdvanceWeather(t, restored)
	}
	if got := weightOf(mustRegionWeather(t, restored, "r1").Modifiers, impl.WeatherRain); !closeEnough(got, 1) {
		t.Fatalf("restored r1 rain weight after arrival = %v, want 1", got)
	}
	if got := weightOf(mustRegionWeather(t, s, "r1").Modifiers, impl.WeatherRain); !closeEnough(got, 0.5) {
		t.Fatalf("original r1 rain weight = %v, want 0.5", got)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newWeather(validWeatherConfig())
	mustRegion(t, s, "r1", impl.WeatherClear)
	mustStart(t, s, impl.WeatherRain, []string{"r1"})
	mustAdvanceWeather(t, s)
	before := s.Stats()
	beforeView := mustRegionWeather(t, s, "r1")
	if err := s.Restore([]byte("not-weather")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", s.Stats(), before)
	}
	afterView := mustRegionWeather(t, s, "r1")
	if len(afterView.Modifiers) != len(beforeView.Modifiers) {
		t.Fatalf("modifiers after bad restore = %+v, want %+v", afterView.Modifiers, beforeView.Modifiers)
	}
}
