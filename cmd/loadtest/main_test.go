package main

import "testing"

func TestPercentileNearestRank(t *testing.T) {
	sorted := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	cases := []struct {
		p    float64
		want float64
	}{
		{50, 5}, {95, 10}, {99, 10}, {100, 10}, {1, 1},
	}
	for _, c := range cases {
		if got := percentile(sorted, c.p); got != c.want {
			t.Errorf("percentile(p%v) = %v, want %v", c.p, got, c.want)
		}
	}
	if got := percentile(nil, 99); got != 0 {
		t.Errorf("percentile(nil) = %v, want 0", got)
	}
}

func TestBuildNodesFanout(t *testing.T) {
	nodes := buildNodes(options{scenario: "fanout", fanout: 3, task: "delay", delayMS: 50})
	if len(nodes) != 5 {
		t.Fatalf("fanout 3 -> %d nodes, want 5 (root+3+join)", len(nodes))
	}
	joinDeps, _ := nodes[4]["depends_on"].([]string)
	if len(joinDeps) != 3 {
		t.Errorf("join depends_on = %v, want 3 branches", joinDeps)
	}
}
