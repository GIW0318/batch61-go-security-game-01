package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-render-10"
)

const poseEpsilon = 1e-9

func poseConfig() impl.PosePlanConfig {
	return impl.PosePlanConfig{FrameSeconds: 1.0, BonesPerFrame: 4}
}

func newPlanner() *impl.PoseSamplePlanner {
	return impl.NewPoseSamplePlanner(poseConfig())
}

func mustClip(t *testing.T, p *impl.PoseSamplePlanner, start, end float64) {
	t.Helper()
	if err := p.SetClip(start, end); err != nil {
		t.Fatalf("SetClip(%v, %v) failed: %v", start, end, err)
	}
}

func mustTrack(t *testing.T, p *impl.PoseSamplePlanner, boneID string, mode impl.InterpMode, keys []impl.TrackKey) {
	t.Helper()
	if err := p.AddTrack(boneID, mode, keys); err != nil {
		t.Fatalf("AddTrack(%q) failed: %v", boneID, err)
	}
}

func mustPlay(t *testing.T, p *impl.PoseSamplePlanner, speed float64) {
	t.Helper()
	if err := p.Play(speed); err != nil {
		t.Fatalf("Play(%v) failed: %v", speed, err)
	}
}

func mustAdvance(t *testing.T, p *impl.PoseSamplePlanner) impl.PoseFrame {
	t.Helper()
	frame, err := p.AdvanceFrame()
	if err != nil {
		t.Fatalf("AdvanceFrame failed: %v", err)
	}
	return frame
}

func nearPose(a, b float64) bool {
	return math.Abs(a-b) <= poseEpsilon
}

func TestClipValidationAndStoppedAdvance(t *testing.T) {
	p := newPlanner()
	if cfg := p.Config(); !nearPose(cfg.FrameSeconds, 1.0) || cfg.BonesPerFrame != 4 {
		t.Fatalf("Config = %+v, want one second frames and four bones", cfg)
	}
	if err := p.SetClip(2, 2); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("equal clip bounds error = %v, want ErrInvalidClip", err)
	}
	if err := p.SetClip(2, 1); !errors.Is(err, impl.ErrInvalidClip) {
		t.Fatalf("reversed clip bounds error = %v, want ErrInvalidClip", err)
	}
	mustClip(t, p, 0, 4)
	if state := p.State(); state != impl.PoseStopped {
		t.Fatalf("initial state = %q, want stopped", state)
	}
	if _, err := p.AdvanceFrame(); !errors.Is(err, impl.ErrNotPlaying) {
		t.Fatalf("advance while stopped error = %v, want ErrNotPlaying", err)
	}
	if err := p.Play(-1); !errors.Is(err, impl.ErrInvalidSpeed) {
		t.Fatalf("negative speed error = %v, want ErrInvalidSpeed", err)
	}
}

func TestAddTrackValidation(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	keys := []impl.TrackKey{{Time: 0, Value: 0}, {Time: 2, Value: 10}}
	if err := p.AddTrack("", impl.InterpStep, keys); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank bone error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddTrack("root", impl.InterpStep, nil); !errors.Is(err, impl.ErrEmptyTrack) {
		t.Fatalf("empty track error = %v, want ErrEmptyTrack", err)
	}
	unordered := []impl.TrackKey{{Time: 2, Value: 10}, {Time: 1, Value: 5}}
	if err := p.AddTrack("root", impl.InterpStep, unordered); !errors.Is(err, impl.ErrKeyOrder) {
		t.Fatalf("unordered keys error = %v, want ErrKeyOrder", err)
	}
	outside := []impl.TrackKey{{Time: 0, Value: 0}, {Time: 5, Value: 10}}
	if err := p.AddTrack("root", impl.InterpStep, outside); !errors.Is(err, impl.ErrKeyOutOfRange) {
		t.Fatalf("outside key error = %v, want ErrKeyOutOfRange", err)
	}
	if err := p.AddTrack("root", impl.InterpMode("smooth"), keys); !errors.Is(err, impl.ErrInvalidInterp) {
		t.Fatalf("unknown interpolation error = %v, want ErrInvalidInterp", err)
	}
	mustTrack(t, p, "root", impl.InterpStep, keys)
	if err := p.AddTrack("root", impl.InterpStep, keys); !errors.Is(err, impl.ErrBoneExists) {
		t.Fatalf("duplicate bone error = %v, want ErrBoneExists", err)
	}
	if got := p.TrackCount(); got != 1 {
		t.Fatalf("track count = %d, want 1", got)
	}
}

func TestAddEventKeyValidation(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	if err := p.AddEventKey("", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank event error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddEventKey("ev-a", -1); !errors.Is(err, impl.ErrKeyOutOfRange) {
		t.Fatalf("negative event time error = %v, want ErrKeyOutOfRange", err)
	}
	if err := p.AddEventKey("ev-a", 5); !errors.Is(err, impl.ErrKeyOutOfRange) {
		t.Fatalf("event past clip error = %v, want ErrKeyOutOfRange", err)
	}
	if err := p.AddEventKey("ev-a", 1); err != nil {
		t.Fatalf("AddEventKey failed: %v", err)
	}
	if err := p.AddEventKey("ev-a", 2); !errors.Is(err, impl.ErrEventExists) {
		t.Fatalf("duplicate event error = %v, want ErrEventExists", err)
	}
	if err := p.AddEventKey("ev-b", 1); err != nil {
		t.Fatalf("event at the same time failed: %v", err)
	}
}

func TestPlayPauseStopStates(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	mustPlay(t, p, 1)
	if state := p.State(); state != impl.PosePlaying {
		t.Fatalf("state after play = %q, want playing", state)
	}
	if err := p.Pause(); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if state := p.State(); state != impl.PosePaused {
		t.Fatalf("state after pause = %q, want paused", state)
	}
	if _, err := p.AdvanceFrame(); !errors.Is(err, impl.ErrNotPlaying) {
		t.Fatalf("advance while paused error = %v, want ErrNotPlaying", err)
	}
	mustPlay(t, p, 1)
	if err := p.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if state := p.State(); state != impl.PoseStopped {
		t.Fatalf("state after stop = %q, want stopped", state)
	}
	if got := p.LocalTime(); !nearPose(got, 0) {
		t.Fatalf("local time after stop = %v, want 0", got)
	}
}

func TestAdvanceFrameMovesLocalTime(t *testing.T) {
	cfg := poseConfig()
	cfg.FrameSeconds = 0.5
	p := impl.NewPoseSamplePlanner(cfg)
	mustClip(t, p, 0, 4)
	mustPlay(t, p, 1)
	first := mustAdvance(t, p)
	if !nearPose(first.LocalTime, 0.5) || first.Frame != 1 || first.Wrapped {
		t.Fatalf("first frame = %+v, want local time 0.5 without wrap", first)
	}
	second := mustAdvance(t, p)
	if !nearPose(second.LocalTime, 1.0) || second.Frame != 2 {
		t.Fatalf("second frame = %+v, want local time 1.0", second)
	}
}

func TestWrapPreservesExcessTime(t *testing.T) {
	cfg := poseConfig()
	cfg.FrameSeconds = 1.5
	p := impl.NewPoseSamplePlanner(cfg)
	mustClip(t, p, 0, 4)
	mustPlay(t, p, 1)
	mustAdvance(t, p)
	mustAdvance(t, p)
	third := mustAdvance(t, p)
	if !third.Wrapped {
		t.Fatalf("third frame = %+v, want a wrapped frame", third)
	}
	if !nearPose(third.LocalTime, 0.5) {
		t.Fatalf("wrapped local time = %v, want 0.5", third.LocalTime)
	}
}

func TestLargeExcessWrapsByModulo(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	mustPlay(t, p, 2.5)
	mustAdvance(t, p)
	second := mustAdvance(t, p)
	if !second.Wrapped {
		t.Fatalf("second frame = %+v, want a wrapped frame", second)
	}
	if !nearPose(second.LocalTime, 1.0) {
		t.Fatalf("wrapped local time = %v, want 1.0", second.LocalTime)
	}
}

func TestEventsTriggerInTimeOrder(t *testing.T) {
	cfg := poseConfig()
	cfg.FrameSeconds = 2
	p := impl.NewPoseSamplePlanner(cfg)
	mustClip(t, p, 0, 4)
	events := []struct {
		id   string
		when float64
	}{
		{id: "ev-a", when: 0.5},
		{id: "ev-b", when: 1.5},
		{id: "ev-c", when: 2.5},
	}
	for _, event := range events {
		if err := p.AddEventKey(event.id, event.when); err != nil {
			t.Fatalf("AddEventKey(%q) failed: %v", event.id, err)
		}
	}
	mustPlay(t, p, 1)
	first := mustAdvance(t, p)
	wantFirst := []string{"ev-a", "ev-b"}
	if !reflect.DeepEqual(first.Events, wantFirst) {
		t.Fatalf("first events = %v, want %v", first.Events, wantFirst)
	}
	second := mustAdvance(t, p)
	wantSecond := []string{"ev-c"}
	if !reflect.DeepEqual(second.Events, wantSecond) {
		t.Fatalf("second events = %v, want %v", second.Events, wantSecond)
	}
	third := mustAdvance(t, p)
	if !reflect.DeepEqual(third.Events, wantFirst) {
		t.Fatalf("third events = %v, want %v", third.Events, wantFirst)
	}
}

func TestLinearInterpolation(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	mustTrack(t, p, "root", impl.InterpLinear, []impl.TrackKey{{Time: 0, Value: 0}, {Time: 2, Value: 10}})
	mustPlay(t, p, 1)
	first := mustAdvance(t, p)
	if len(first.Sampled) != 1 || !nearPose(first.Sampled[0].Value, 5) {
		t.Fatalf("linear samples = %+v, want root at 5", first.Sampled)
	}
	second := mustAdvance(t, p)
	if len(second.Sampled) != 1 || !nearPose(second.Sampled[0].Value, 10) {
		t.Fatalf("linear samples = %+v, want root at 10", second.Sampled)
	}
}

func TestStepInterpolation(t *testing.T) {
	cfg := poseConfig()
	cfg.FrameSeconds = 1.9
	p := impl.NewPoseSamplePlanner(cfg)
	mustClip(t, p, 0, 4)
	mustTrack(t, p, "root", impl.InterpStep, []impl.TrackKey{{Time: 0, Value: 0}, {Time: 2, Value: 10}})
	mustPlay(t, p, 1)
	first := mustAdvance(t, p)
	if len(first.Sampled) != 1 || !nearPose(first.Sampled[0].Value, 0) {
		t.Fatalf("step samples = %+v, want root at 0 before the key", first.Sampled)
	}
	second := mustAdvance(t, p)
	if len(second.Sampled) != 1 || !nearPose(second.Sampled[0].Value, 10) {
		t.Fatalf("step samples = %+v, want root at 10 after the key", second.Sampled)
	}
}

func TestBoneBudgetLimitsSamplesPerFrame(t *testing.T) {
	cfg := poseConfig()
	cfg.BonesPerFrame = 4
	p := impl.NewPoseSamplePlanner(cfg)
	mustClip(t, p, 0, 4)
	for i := 0; i < 6; i++ {
		boneID := string(rune('a' + i))
		mustTrack(t, p, boneID, impl.InterpStep, []impl.TrackKey{{Time: 0, Value: float64(i)}})
	}
	mustPlay(t, p, 1)
	frame := mustAdvance(t, p)
	if len(frame.Sampled) != 4 {
		t.Fatalf("sampled bones = %d, want 4", len(frame.Sampled))
	}
	seen := make(map[string]bool, len(frame.Sampled))
	for _, pose := range frame.Sampled {
		if seen[pose.BoneID] {
			t.Fatalf("bone %q sampled twice in one frame", pose.BoneID)
		}
		seen[pose.BoneID] = true
	}
}

func TestPauseKeepsTimeAndResumes(t *testing.T) {
	cfg := poseConfig()
	cfg.BonesPerFrame = 2
	p := impl.NewPoseSamplePlanner(cfg)
	mustClip(t, p, 0, 4)
	for i := 0; i < 3; i++ {
		boneID := string(rune('a' + i))
		mustTrack(t, p, boneID, impl.InterpStep, []impl.TrackKey{{Time: 0, Value: float64(i)}})
	}
	mustPlay(t, p, 1)
	first := mustAdvance(t, p)
	if !nearPose(first.LocalTime, 1) || len(first.Sampled) != 2 {
		t.Fatalf("first frame = %+v, want local time 1 with two samples", first)
	}
	if err := p.Pause(); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if got := p.LocalTime(); !nearPose(got, 1) {
		t.Fatalf("local time after pause = %v, want 1", got)
	}
	mustPlay(t, p, 1)
	second := mustAdvance(t, p)
	if !nearPose(second.LocalTime, 2) || len(second.Sampled) != 2 {
		t.Fatalf("second frame = %+v, want local time 2 with two samples", second)
	}
}

func TestStatsCountFramesEventsAndSamples(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	mustTrack(t, p, "a", impl.InterpStep, []impl.TrackKey{{Time: 0, Value: 1}})
	mustTrack(t, p, "b", impl.InterpStep, []impl.TrackKey{{Time: 0, Value: 2}})
	if err := p.AddEventKey("ev-a", 0.5); err != nil {
		t.Fatalf("AddEventKey failed: %v", err)
	}
	mustPlay(t, p, 1)
	mustAdvance(t, p)
	mustAdvance(t, p)
	stats := p.Stats()
	if stats.Frames != 2 || stats.Wraps != 0 || stats.Events != 1 {
		t.Fatalf("frame stats = %+v, want two frames with one event and no wrap", stats)
	}
	if stats.Sampled != 4 {
		t.Fatalf("sampled count = %d, want 4", stats.Sampled)
	}
	if stats.Tracks != 2 || stats.EventKeys != 1 {
		t.Fatalf("track stats = %+v, want two tracks and one event key", stats)
	}
}

func TestSnapshotRestorePreservesPlayback(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	mustTrack(t, p, "root", impl.InterpLinear, []impl.TrackKey{{Time: 0, Value: 0}, {Time: 2, Value: 10}})
	if err := p.AddEventKey("ev-a", 0.5); err != nil {
		t.Fatalf("AddEventKey failed: %v", err)
	}
	mustPlay(t, p, 1)
	mustAdvance(t, p)
	mustAdvance(t, p)
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPlanner()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if state := restored.State(); state != impl.PosePlaying {
		t.Fatalf("restored state = %q, want playing", state)
	}
	if got := restored.LocalTime(); !nearPose(got, 2) {
		t.Fatalf("restored local time = %v, want 2", got)
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	frame := mustAdvance(t, restored)
	if !nearPose(frame.LocalTime, 3) || len(frame.Sampled) != 1 || !nearPose(frame.Sampled[0].Value, 10) {
		t.Fatalf("restored frame = %+v, want local time 3 with root at 10", frame)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsPlayback(t *testing.T) {
	p := newPlanner()
	mustClip(t, p, 0, 4)
	mustTrack(t, p, "root", impl.InterpLinear, []impl.TrackKey{{Time: 0, Value: 0}, {Time: 2, Value: 10}})
	mustPlay(t, p, 1)
	mustAdvance(t, p)
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := p.LocalTime(); !nearPose(got, 1) {
		t.Fatalf("local time after rejected restore = %v, want 1", got)
	}
	frame := mustAdvance(t, p)
	if !nearPose(frame.LocalTime, 2) {
		t.Fatalf("advance after rejected restore = %v, want 2", frame.LocalTime)
	}
}
