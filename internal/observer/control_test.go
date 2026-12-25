//go:build legacy_parked

package observer

import (
	"errors"
	"testing"
)

func TestLateReadCompletionAfterStopIsNotPublished(t *testing.T) {
	c := newControl()
	readGeneration, err := c.beginRead()
	if err != nil {
		t.Fatalf("begin read: %v", err)
	}

	readStarted := make(chan struct{})
	releaseRead := make(chan struct{})
	completion := make(chan bool, 1)
	go func() {
		close(readStarted)
		<-releaseRead // synthetic read remains outstanding until after stop ack
		completion <- c.complete(readGeneration, "late synthetic evidence")
	}()
	<-readStarted

	stopAck := c.stop()
	committed := c.snapshot()
	if !committed.stopped {
		t.Fatal("stop returned before the stopped state was committed")
	}
	if stopAck != committed.generation {
		t.Fatalf("stop ack generation = %d, committed generation = %d", stopAck, committed.generation)
	}
	if stopAck <= readGeneration {
		t.Fatalf("stop did not advance the read generation: read=%d ack=%d", readGeneration, stopAck)
	}
	if c.complete(stopAck, "stopped-generation evidence") {
		t.Fatal("completion using the stopped generation was accepted")
	}
	if len(committed.publications) != 0 {
		t.Fatalf("read published before its held completion was released: %#v", committed.publications)
	}

	close(releaseRead)
	if accepted := <-completion; accepted {
		t.Fatal("late completion was accepted after stop")
	}

	final := c.snapshot()
	if !final.stopped {
		t.Fatal("late completion cleared the stopped state")
	}
	if final.generation != stopAck {
		t.Fatalf("late completion changed generation: got %d, want %d", final.generation, stopAck)
	}
	if len(final.publications) != 0 {
		t.Fatalf("late completion published evidence: %#v", final.publications)
	}
}

func TestActiveReadPublishesAndStopRejectsNewReads(t *testing.T) {
	c := newControl()
	readGeneration, err := c.beginRead()
	if err != nil {
		t.Fatalf("begin read: %v", err)
	}
	if c.complete(readGeneration+1, "wrong-generation evidence") {
		t.Fatal("completion from a mismatched active generation was accepted")
	}
	if !c.complete(readGeneration, "synthetic evidence") {
		t.Fatal("active read completion was rejected")
	}

	stopAck := c.stop()
	if _, err := c.beginRead(); !errors.Is(err, errStopped) {
		t.Fatalf("begin read after stop error = %v, want %v", err, errStopped)
	}
	final := c.snapshot()
	if !final.stopped || final.generation != stopAck {
		t.Fatalf("stopped state = %#v, stop ack = %d", final, stopAck)
	}
	if len(final.publications) != 1 || final.publications[0] != "synthetic evidence" {
		t.Fatalf("active publication state = %#v", final.publications)
	}
}
