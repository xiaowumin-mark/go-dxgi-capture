package dxgicap

import (
	"context"
	"errors"
	"image"
	"sync"
	"testing"
	"time"
)

type scriptedAcquire struct {
	frame *Frame
	err   error
}

type scriptedSession struct {
	mu       sync.Mutex
	displayV Display
	results  []scriptedAcquire
	calls    int
}

func (s *scriptedSession) display() Display {
	return s.displayV
}

func (s *scriptedSession) acquire(context.Context) (*Frame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls++
	if len(s.results) == 0 {
		return nil, ErrTimeout
	}
	result := s.results[0]
	s.results = s.results[1:]
	return result.frame, result.err
}

func (s *scriptedSession) close() error {
	return nil
}

func (s *scriptedSession) acquireCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestSnapshotRetriesTimeout(t *testing.T) {
	session := &scriptedSession{
		displayV: Display{ID: "test", Bounds: image.Rect(0, 0, 1, 1), Primary: true},
		results: []scriptedAcquire{
			{err: ErrTimeout},
			{err: ErrTimeout},
			{frame: &Frame{
				Bounds: image.Rect(0, 0, 1, 1),
				Format: PixelFormatBGRA8,
				Stride: 4,
				Pix:    []byte{3, 2, 1, 255},
			}},
		},
	}
	capturer := &Capturer{
		backend: "test",
		display: session.display(),
		options: Options{SnapshotTimeout: time.Second},
		session: session,
	}

	img, err := capturer.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 1 || got.G != 2 || got.B != 3 || got.A != 255 {
		t.Fatalf("unexpected pixel: %v", got)
	}
	if session.acquireCalls() != 3 {
		t.Fatalf("unexpected acquire count: %d", session.acquireCalls())
	}
}

func TestSnapshotTimeoutCanBeDisabled(t *testing.T) {
	session := &scriptedSession{
		displayV: Display{ID: "test", Bounds: image.Rect(0, 0, 1, 1), Primary: true},
		results:  []scriptedAcquire{{err: ErrTimeout}, {err: nil}},
	}
	capturer := &Capturer{
		backend: "test",
		display: session.display(),
		options: Options{SnapshotTimeout: 0},
		session: session,
	}

	_, err := capturer.Snapshot(context.Background())
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout, got %v", err)
	}
	if session.acquireCalls() != 1 {
		t.Fatalf("unexpected acquire count: %d", session.acquireCalls())
	}
}

func TestFrameReaderRepeatsLastFrameAtConstantRate(t *testing.T) {
	session := &scriptedSession{
		displayV: Display{ID: "test", Bounds: image.Rect(0, 0, 1, 1), Primary: true},
		results: []scriptedAcquire{
			{frame: &Frame{
				Bounds: image.Rect(0, 0, 1, 1),
				Format: PixelFormatBGRA8,
				Stride: 4,
				Pix:    []byte{3, 2, 1, 255},
			}},
			{err: ErrTimeout},
		},
	}
	capturer := &Capturer{
		backend: "test",
		display: session.display(),
		options: Options{SnapshotTimeout: time.Second},
		session: session,
	}
	reader := capturer.NewReader(WithMaxFPS(0), WithFramePolicy(FrameConstantRate))
	defer reader.Close()

	first, err := reader.Next(context.Background())
	if err != nil {
		t.Fatalf("first Next returned error: %v", err)
	}
	if first.Repeated {
		t.Fatal("first frame should not be repeated")
	}
	if first.Sequence != 1 {
		t.Fatalf("unexpected first sequence: %d", first.Sequence)
	}

	second, err := reader.Next(context.Background())
	if err != nil {
		t.Fatalf("second Next returned error: %v", err)
	}
	if !second.Repeated {
		t.Fatal("second frame should be repeated")
	}
	if second.Sequence != 2 {
		t.Fatalf("unexpected second sequence: %d", second.Sequence)
	}
	if string(second.Pix) != string(first.Pix) {
		t.Fatalf("repeated pixels changed: got %v want %v", second.Pix, first.Pix)
	}
}

func TestWindowDisplayRegionChoosesLargestIntersection(t *testing.T) {
	window := Window{Bounds: image.Rect(90, 10, 160, 70)}
	displays := []Display{
		{ID: "left", Bounds: image.Rect(0, 0, 100, 100)},
		{ID: "right", Bounds: image.Rect(100, 0, 200, 100)},
	}

	display, region, ok := windowDisplayRegion(window, displays)
	if !ok {
		t.Fatal("expected display match")
	}
	if display.ID != "right" {
		t.Fatalf("unexpected display: %s", display.ID)
	}
	if region != image.Rect(0, 10, 60, 70) {
		t.Fatalf("unexpected region: %v", region)
	}
}

func TestLocalizeMetadata(t *testing.T) {
	region := image.Rect(10, 20, 30, 40)

	dirty := localizeDirtyRects([]image.Rectangle{
		image.Rect(0, 0, 5, 5),
		image.Rect(15, 25, 20, 30),
		image.Rect(25, 35, 35, 45),
	}, region)
	wantDirty := []image.Rectangle{
		image.Rect(5, 5, 10, 10),
		image.Rect(15, 15, 20, 20),
	}
	if len(dirty) != len(wantDirty) {
		t.Fatalf("unexpected dirty rect count: got %d want %d", len(dirty), len(wantDirty))
	}
	for i := range wantDirty {
		if dirty[i] != wantDirty[i] {
			t.Fatalf("dirty rect %d: got %v want %v", i, dirty[i], wantDirty[i])
		}
	}

	moves := localizeMoveRects([]MoveRect{
		{Source: image.Pt(11, 21), Destination: image.Rect(15, 25, 20, 30)},
		{Source: image.Pt(0, 0), Destination: image.Rect(15, 25, 20, 30)},
	}, region)
	if len(moves) != 1 {
		t.Fatalf("unexpected move rect count: %d", len(moves))
	}
	if moves[0].Source != image.Pt(1, 1) || moves[0].Destination != image.Rect(5, 5, 10, 10) {
		t.Fatalf("unexpected move rect: %+v", moves[0])
	}

	pointer := localizePointer(true, image.Pt(12, 22), region)
	if !pointer.Visible || pointer.Position != image.Pt(2, 2) {
		t.Fatalf("unexpected pointer: %+v", pointer)
	}
	if pointer := localizePointer(true, image.Pt(0, 0), region); pointer.Visible {
		t.Fatalf("expected pointer outside region to be hidden: %+v", pointer)
	}
}
