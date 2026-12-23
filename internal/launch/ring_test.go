package launch

import (
	"fmt"
	"sync"
	"testing"
)

func TestLogRingKeepsAllWithinCapacity(t *testing.T) {
	ring := NewLogRing(10)
	if got := ring.Lines(); len(got) != 0 {
		t.Errorf("空缓冲应返回空切片，实际 %v", got)
	}
	for i := 0; i < 5; i++ {
		ring.Add(fmt.Sprintf("line-%d", i))
	}
	got := ring.Lines()
	if len(got) != 5 {
		t.Fatalf("行数 = %d，期望 5", len(got))
	}
	if got[0] != "line-0" || got[4] != "line-4" {
		t.Errorf("顺序不对: %v", got)
	}
}

func TestLogRingDropsOldestWhenFull(t *testing.T) {
	ring := NewLogRing(3)
	for i := 0; i < 5; i++ {
		ring.Add(fmt.Sprintf("line-%d", i))
	}
	got := ring.Lines()
	want := []string{"line-2", "line-3", "line-4"}
	if len(got) != len(want) {
		t.Fatalf("行数 = %d，期望 %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Lines()[%d] = %q，期望 %q", i, got[i], want[i])
		}
	}
	if ring.Len() != 3 {
		t.Errorf("Len() = %d，期望 3", ring.Len())
	}
}

func TestLogRingLinesReturnsCopy(t *testing.T) {
	ring := NewLogRing(4)
	ring.Add("a")
	lines := ring.Lines()
	lines[0] = "changed"
	if ring.Lines()[0] != "a" {
		t.Errorf("Lines 应返回副本，不能影响缓冲内容")
	}
}

func TestLogRingConcurrent(t *testing.T) {
	ring := NewLogRing(100)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				ring.Add(fmt.Sprintf("g%d-%d", n, j))
				_ = ring.Lines()
			}
		}(i)
	}
	wg.Wait()
	if ring.Len() != 100 {
		t.Errorf("并发写入后 Len() = %d，期望 100", ring.Len())
	}
}

func TestLogRingNilSafe(t *testing.T) {
	var ring *LogRing
	ring.Add("x")
	if got := ring.Lines(); len(got) != 0 {
		t.Errorf("nil 缓冲应返回空切片: %v", got)
	}
	if ring.Len() != 0 {
		t.Errorf("nil 缓冲 Len 应为 0")
	}
}
