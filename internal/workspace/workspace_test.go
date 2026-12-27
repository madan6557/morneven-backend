package workspace

import "testing"

func TestComputeProgressCountsActiveLeavesOnly(t *testing.T) {
	tasks := []TaskNode{
		{ID: "parent", Status: "open", Children: []TaskNode{
			{ID: "c1", Status: "done"},
			{ID: "c2", Status: "open"},
			{ID: "c3", Status: "open", Archived: true},
		}},
		{ID: "standalone", Status: "done"},
	}
	if got := ComputeProgress(tasks); got != 66 {
		t.Fatalf("expected 66%%, got %d%%", got)
	}
}
