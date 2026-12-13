package main

import (
	"reflect"
	"testing"
	"time"

	dockerapi "github.com/fsouza/go-dockerclient"
)

func TestDispatchEventsPreservesOrder(t *testing.T) {
	events := make(chan *dockerapi.APIEvents, 4)
	events <- &dockerapi.APIEvents{Status: "start", ID: "a"}
	events <- &dockerapi.APIEvents{Status: "die", ID: "a"}
	events <- &dockerapi.APIEvents{Status: "start", ID: "b"}
	events <- &dockerapi.APIEvents{Status: "start", ID: "a"}
	close(events)

	var calls []string
	dispatchEvents(events,
		func(id string) { calls = append(calls, "start "+id) },
		func(id string) { calls = append(calls, "die "+id) },
	)

	want := []string{"start a", "die a", "start b", "start a"}
	if !reflect.DeepEqual(want, calls) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
}

func TestDispatchEventsIgnoresOtherStatuses(t *testing.T) {
	events := make(chan *dockerapi.APIEvents, 2)
	events <- &dockerapi.APIEvents{Status: "exec_start", ID: "a"}
	events <- &dockerapi.APIEvents{Status: "health_status", ID: "a"}
	close(events)

	called := false
	dispatchEvents(events,
		func(string) { called = true },
		func(string) { called = true },
	)
	if called {
		t.Error("a handler ran for an unrelated event status")
	}
}

func TestDispatchEventsWaitsForTheHandler(t *testing.T) {
	events := make(chan *dockerapi.APIEvents, 2)
	events <- &dockerapi.APIEvents{Status: "start", ID: "a"}
	events <- &dockerapi.APIEvents{Status: "die", ID: "a"}
	close(events)

	started := make(chan struct{})
	release := make(chan struct{})
	dieCalled := make(chan struct{}, 1)
	done := make(chan struct{})

	go func() {
		dispatchEvents(events,
			func(string) { close(started); <-release },
			func(string) { dieCalled <- struct{}{} },
		)
		close(done)
	}()

	<-started
	select {
	case <-dieCalled:
		t.Fatal("the die handler ran while the start handler was still running")
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	select {
	case <-dieCalled:
	case <-time.After(time.Second):
		t.Fatal("the die handler did not run after the start handler finished")
	}
	<-done
}
