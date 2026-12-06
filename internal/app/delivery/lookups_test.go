package delivery

import (
	"errors"
	"testing"
)

func TestCachedLoadsOncePerID(t *testing.T) {
	m := map[int64]*string{}
	calls := 0
	name := "sink"
	load := func() (*string, error) { calls++; return &name, nil }
	for range 3 {
		if v, err := cached(m, 7, load); err != nil || *v != "sink" {
			t.Fatalf("cached = %v, %v", v, err)
		}
	}
	if calls != 1 {
		t.Fatalf("load calls = %d, want 1", calls)
	}

	// nil 结果（如已删除的 Flow）也缓存，不重复查询。
	nilCalls := 0
	for range 2 {
		if v, _ := cached(m, 8, func() (*string, error) { nilCalls++; return nil, nil }); v != nil {
			t.Fatal("want nil")
		}
	}
	if nilCalls != 1 {
		t.Fatalf("nil load calls = %d, want 1", nilCalls)
	}

	// 错误不缓存，下次重试。
	errCalls := 0
	for range 2 {
		if _, err := cached(m, 9, func() (*string, error) { errCalls++; return nil, errors.New("boom") }); err == nil {
			t.Fatal("want error")
		}
	}
	if errCalls != 2 {
		t.Fatalf("error load calls = %d, want 2", errCalls)
	}
}
