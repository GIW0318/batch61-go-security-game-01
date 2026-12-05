package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-av-01"
)

func hdrStatic(gen, max, min int) *impl.StaticMastering {
	return &impl.StaticMastering{Generation: gen, MaxNits: max, MinNits: min, Primaries: "bt2020"}
}

func newHdrSegmenter(maxSegments, maxOverPeak int) *impl.HdrMetadataSegmenter {
	return impl.NewHdrMetadataSegmenter(impl.SegmentConfig{MaxSegments: maxSegments, MaxOverPeak: maxOverPeak})
}

func appendHdrFrame(t *testing.T, s *impl.HdrMetadataSegmenter, decl impl.FrameDecl) impl.FrameView {
	t.Helper()
	view, err := s.AppendFrame(decl)
	if err != nil {
		t.Fatalf("AppendFrame(%+v) failed: %v", decl, err)
	}
	return view
}

func TestConfigAndFirstFrame(t *testing.T) {
	s := newHdrSegmenter(4, 3)
	if got := s.Config(); got.MaxSegments != 4 || got.MaxOverPeak != 3 {
		t.Fatalf("Config = %+v, want four segments and three over-peak records", got)
	}
	if _, ok := s.QueryFrame(0); ok {
		t.Fatal("QueryFrame reported a frame before any append")
	}
	if got := len(s.Segments()); got != 0 {
		t.Fatalf("Segments length = %d, want 0", got)
	}
	if got := s.Stats(); got != (impl.SegmentStats{}) {
		t.Fatalf("Stats = %+v, want zero", got)
	}
	if _, ok := s.LastStatic(); ok {
		t.Fatal("LastStatic reported a value before registration")
	}
	if _, ok := s.PendingDynamic(); ok {
		t.Fatal("PendingDynamic reported a value before any declaration")
	}
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	if view.SegmentIndex != 0 || view.StaticGeneration != 1 {
		t.Fatalf("first frame view = %+v, want segment 0 with static generation 1", view)
	}
}

func TestAppendFirstFrameResolvesStaticSegment(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	if view.Kind != impl.SegmentKindStatic {
		t.Fatalf("Kind = %q, want %q", view.Kind, impl.SegmentKindStatic)
	}
	if view.StaticGeneration != 1 || view.MaxNits != 1000 || view.Dynamic != 0 {
		t.Fatalf("resolved metadata = %+v, want generation 1, 1000 nits and dynamic 0", view)
	}
	if view.OverPeak || view.Fallback || view.PeakNits != 800 {
		t.Fatalf("first frame = %+v, want no over-peak and no fallback", view)
	}
	query, ok := s.QueryFrame(0)
	if !ok || !reflect.DeepEqual(query, view) {
		t.Fatalf("QueryFrame(0) = %+v/%v, want %+v", query, ok, view)
	}
	segments := s.Segments()
	if len(segments) != 1 {
		t.Fatalf("Segments length = %d, want 1", len(segments))
	}
	segment := segments[0]
	if segment.Index != 0 || segment.StartFrame != 0 || segment.Frames != 1 || segment.Sealed {
		t.Fatalf("segment = %+v, want one open segment starting at frame 0", segment)
	}
	if segment.Kind != impl.SegmentKindStatic || segment.StaticGeneration != 1 || segment.Dynamic != 0 {
		t.Fatalf("segment metadata = %+v, want static generation 1 and dynamic 0", segment)
	}
	if stats := s.Stats(); stats.Segments != 1 || stats.SealedSegments != 0 || stats.Frames != 1 {
		t.Fatalf("Stats = %+v, want one open segment and one frame", stats)
	}
}

func TestFrameOrderRejected(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	if _, err := s.AppendFrame(impl.FrameDecl{Frame: 1, PeakNits: 100, Static: hdrStatic(1, 1000, 1)}); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("skipped frame error = %v, want ErrFrameOrder", err)
	}
	if _, err := s.AppendFrame(impl.FrameDecl{Frame: 0, PeakNits: 100, Static: hdrStatic(1, 1000, 1)}); err != nil {
		t.Fatalf("first frame failed: %v", err)
	}
	if _, err := s.AppendFrame(impl.FrameDecl{Frame: 0, PeakNits: 100}); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	if stats := s.Stats(); stats.Frames != 1 || stats.Segments != 1 {
		t.Fatalf("Stats after rejected frames = %+v, want one segment and one frame", stats)
	}
}

func TestInvalidStaticRejected(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	cases := []impl.FrameDecl{
		{Frame: 0, PeakNits: 100, Static: hdrStatic(0, 1000, 1)},
		{Frame: 0, PeakNits: 100, Static: hdrStatic(1, 0, 0)},
		{Frame: 0, PeakNits: 100, Static: hdrStatic(1, 800, 900)},
		{Frame: 0, PeakNits: 0, Static: hdrStatic(1, 1000, 1)},
	}
	for _, decl := range cases {
		if _, err := s.AppendFrame(decl); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("AppendFrame(%+v) error = %v, want ErrInvalidRequest", decl, err)
		}
	}
	if stats := s.Stats(); stats != (impl.SegmentStats{}) {
		t.Fatalf("Stats after rejected static declarations = %+v, want zero", stats)
	}
}

func TestDuplicateStaticRejected(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	if _, err := s.AppendFrame(impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Static: hdrStatic(1, 1200, 1)}); !errors.Is(err, impl.ErrStaticExists) {
		t.Fatalf("duplicate generation error = %v, want ErrStaticExists", err)
	}
	if stats := s.Stats(); stats.Frames != 1 || stats.Segments != 1 {
		t.Fatalf("Stats after duplicate static = %+v, want one frame and one segment", stats)
	}
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Static: hdrStatic(2, 1200, 1)})
	if view.SegmentIndex != 1 || view.StaticGeneration != 2 {
		t.Fatalf("new generation view = %+v, want segment 1 with generation 2", view)
	}
}

func TestKeyframeDynamicOpensSegment(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Dynamic: 5, HasDynamic: true, Static: hdrStatic(2, 1200, 1)})
	if view.SegmentIndex != 1 || view.Kind != impl.SegmentKindDynamic {
		t.Fatalf("view = %+v, want a dynamic segment at index 1", view)
	}
	if view.Dynamic != 5 || view.StaticGeneration != 2 || view.MaxNits != 1200 {
		t.Fatalf("view metadata = %+v, want dynamic 5 on generation 2", view)
	}
	segments := s.Segments()
	if len(segments) != 2 || !segments[0].Sealed || segments[0].EndFrame != 0 {
		t.Fatalf("segments = %+v, want the first segment sealed at frame 0", segments)
	}
	if _, ok := s.PendingDynamic(); ok {
		t.Fatal("pending dynamic value survived the keyframe that consumed it")
	}
	if stats := s.Stats(); stats.Segments != 2 || stats.SealedSegments != 1 || stats.Frames != 2 {
		t.Fatalf("Stats = %+v, want two segments and one sealed", stats)
	}
}

func TestNonKeyframeStaysInSegment(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, PeakNits: 500})
	if view.SegmentIndex != 0 || view.Kind != impl.SegmentKindStatic || view.Dynamic != 0 {
		t.Fatalf("non-keyframe view = %+v, want it inside the static segment", view)
	}
	if view.OverPeak || view.Fallback {
		t.Fatalf("non-keyframe view = %+v, want no over-peak and no fallback", view)
	}
	segments := s.Segments()
	if len(segments) != 1 || segments[0].Frames != 2 || segments[0].Sealed {
		t.Fatalf("segments = %+v, want one open segment with two frames", segments)
	}
	if stats := s.Stats(); stats.Frames != 2 || stats.Segments != 1 {
		t.Fatalf("Stats = %+v, want two frames in one segment", stats)
	}
}

func TestKeyframeSameDynamicNoNewSegment(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Dynamic: 0, HasDynamic: true})
	if view.SegmentIndex != 0 {
		t.Fatalf("view segment = %d, want the existing segment 0", view.SegmentIndex)
	}
	if stats := s.Stats(); stats.Segments != 1 || stats.Frames != 2 {
		t.Fatalf("Stats = %+v, want two frames in one segment", stats)
	}
	if _, ok := s.PendingDynamic(); ok {
		t.Fatal("equal keyframe dynamic value stayed pending")
	}
}

func TestKeyframeStaticOnlyOpensSegment(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Static: hdrStatic(2, 1100, 2)})
	if view.SegmentIndex != 1 || view.Kind != impl.SegmentKindStatic {
		t.Fatalf("view = %+v, want a static segment at index 1", view)
	}
	if view.StaticGeneration != 2 || view.MaxNits != 1100 || view.Dynamic != 0 {
		t.Fatalf("view metadata = %+v, want generation 2 with inherited dynamic 0", view)
	}
	if last, ok := s.LastStatic(); !ok || last.Generation != 2 || last.MaxNits != 1100 {
		t.Fatalf("LastStatic = %+v/%v, want generation 2", last, ok)
	}
}

func TestFallbackSegmentReferencesRegisteredStatic(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Dynamic: 7, HasDynamic: true})
	if view.SegmentIndex != 1 || view.Kind != impl.SegmentKindFallback || !view.Fallback {
		t.Fatalf("view = %+v, want a fallback segment at index 1", view)
	}
	if view.StaticGeneration != 1 || view.MaxNits != 1000 || view.Dynamic != 7 {
		t.Fatalf("fallback metadata = %+v, want generation 1 with dynamic 7", view)
	}
	if stats := s.Stats(); stats.FallbackSegments != 1 || stats.Segments != 2 {
		t.Fatalf("Stats = %+v, want one fallback segment", stats)
	}
}

func TestOverPeakStrictlyGreater(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 900, Static: hdrStatic(1, 1000, 1)})
	over := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 801, Static: hdrStatic(2, 800, 1)})
	if !over.OverPeak || over.PeakNits != 801 || over.MaxNits != 800 {
		t.Fatalf("over-peak view = %+v, want the 801 nit frame marked", over)
	}
	under := appendHdrFrame(t, s, impl.FrameDecl{Frame: 2, PeakNits: 700})
	if under.OverPeak || under.PeakNits != 700 {
		t.Fatalf("under-peak view = %+v, want it not marked", under)
	}
	segments := s.Segments()
	if len(segments) != 2 {
		t.Fatalf("Segments length = %d, want 2", len(segments))
	}
	if !reflect.DeepEqual(segments[1].OverPeakFrames, []int{1}) {
		t.Fatalf("over-peak records = %v, want [1]", segments[1].OverPeakFrames)
	}
	if stats := s.Stats(); stats.OverPeakFrames != 1 {
		t.Fatalf("Stats over-peak = %d, want 1", stats.OverPeakFrames)
	}
}

func TestSegmentBudgetRejectsWithoutMutation(t *testing.T) {
	s := newHdrSegmenter(1, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	if _, err := s.AppendFrame(impl.FrameDecl{Frame: 1, Keyframe: true, PeakNits: 900, Static: hdrStatic(2, 1100, 1)}); !errors.Is(err, impl.ErrSegmentBudget) {
		t.Fatalf("segment budget error = %v, want ErrSegmentBudget", err)
	}
	if stats := s.Stats(); stats.Segments != 1 || stats.Frames != 1 {
		t.Fatalf("Stats after budget rejection = %+v, want one frame in one segment", stats)
	}
	if _, ok := s.QueryFrame(1); ok {
		t.Fatal("budget rejection still appended the frame")
	}
	if last, ok := s.LastStatic(); !ok || last.Generation != 1 {
		t.Fatalf("LastStatic = %+v/%v, want generation 1 to remain registered", last, ok)
	}
	view := appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, PeakNits: 700})
	if view.SegmentIndex != 0 {
		t.Fatalf("view segment = %d, want the existing segment 0", view.SegmentIndex)
	}
	if stats := s.Stats(); stats.Segments != 1 || stats.Frames != 2 {
		t.Fatalf("Stats after recovery = %+v, want two frames in one segment", stats)
	}
}

func TestConcurrentAppendSingleWinner(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.AppendFrame(impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
			continue
		}
		if !errors.Is(err, impl.ErrFrameOrder) {
			t.Fatalf("concurrent append error = %v, want ErrFrameOrder", err)
		}
	}
	if success != 1 {
		t.Fatalf("successful appends = %d, want exactly 1", success)
	}
	if stats := s.Stats(); stats.Frames != 1 || stats.Segments != 1 {
		t.Fatalf("Stats after concurrent append = %+v, want one frame and one segment", stats)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 900, Static: hdrStatic(1, 1000, 1)})
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 1, PeakNits: 950})
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 2, Keyframe: true, PeakNits: 1100, Dynamic: 9, HasDynamic: true})
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 3, PeakNits: 900, Dynamic: 12, HasDynamic: true})
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHdrSegmenter(4, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if !reflect.DeepEqual(restored.Stats(), s.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if !reflect.DeepEqual(restored.Segments(), s.Segments()) {
		t.Fatalf("restored segments = %+v, want %+v", restored.Segments(), s.Segments())
	}
	for frame := 0; frame < 4; frame++ {
		want, ok := s.QueryFrame(frame)
		if !ok {
			t.Fatalf("source lost frame %d", frame)
		}
		got, ok := restored.QueryFrame(frame)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("restored frame %d = %+v/%v, want %+v", frame, got, ok, want)
		}
	}
	if pending, ok := restored.PendingDynamic(); !ok || pending != 12 {
		t.Fatalf("restored pending dynamic = %d/%v, want 12", pending, ok)
	}
	view := appendHdrFrame(t, restored, impl.FrameDecl{Frame: 4, Keyframe: true, PeakNits: 900, Dynamic: 12, HasDynamic: true})
	if view.SegmentIndex != 2 || view.Kind != impl.SegmentKindFallback || view.Dynamic != 12 {
		t.Fatalf("frame after restore = %+v, want fallback segment 2 with dynamic 12", view)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newHdrSegmenter(4, 4)
	appendHdrFrame(t, s, impl.FrameDecl{Frame: 0, PeakNits: 800, Static: hdrStatic(1, 1000, 1)})
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := s.Stats(); stats.Frames != 1 || stats.Segments != 1 {
		t.Fatalf("Stats after bad restore = %+v, want one frame and one segment", stats)
	}
	if view, ok := s.QueryFrame(0); !ok || view.StaticGeneration != 1 {
		t.Fatalf("frame after bad restore = %+v/%v, want generation 1", view, ok)
	}
	if last, ok := s.LastStatic(); !ok || last.Generation != 1 {
		t.Fatalf("LastStatic after bad restore = %+v/%v, want generation 1", last, ok)
	}
}
