package runtime

import (
	"fmt"
	"testing"

	domain "github.com/duck8823/traceary/domain/runtime"
)

func TestReleasedLaunchesIsAFIFOBoundedWindow(t *testing.T) {
	var window releasedLaunches
	total := domain.MaxReleasedLaunchRequests + 3
	for i := range total {
		window.add(LaunchRequest{RequestID: fmt.Sprintf("r-%d", i)}, domain.RunSnapshot{ExitCode: i})
	}
	if len(window.byRequest) != domain.MaxReleasedLaunchRequests || len(window.order) != domain.MaxReleasedLaunchRequests {
		t.Fatalf("window size = %d/%d, want %d", len(window.byRequest), len(window.order), domain.MaxReleasedLaunchRequests)
	}
	tests := []struct {
		name      string
		requestID string
		found     bool
	}{
		{name: "oldest ids beyond the window are forgotten", requestID: "r-2", found: false},
		{name: "the oldest id inside the window is kept", requestID: "r-3", found: true},
		{name: "the newest id is kept", requestID: fmt.Sprintf("r-%d", total-1), found: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, found := window.lookup(tt.requestID); found != tt.found {
				t.Fatalf("lookup(%s) found = %v, want %v", tt.requestID, found, tt.found)
			}
		})
	}
}
