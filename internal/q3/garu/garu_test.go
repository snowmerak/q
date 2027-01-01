package garu

import (
	"os"
	"testing"
)

func TestTerms(t *testing.T) {
	dir := os.Getenv("Q3_GARU_DIR")
	if dir == "" {
		t.Skip("set Q3_GARU_DIR to garu-ko@0.15.8")
	}
	g, err := New(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := g.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, tc := range [][2]string{{"서울에서 자전거를 빌렸다. Qdrant_36", "서울 에서 자전거 를 빌리 었 다 qdrant 36"}, {"서울의 자전거", "서울 의 자전거"}, {"서울 서울", "서울 서울"}, {"!!!", ""}} {
		v, err := g.Terms(t.Context(), tc[0])
		if err != nil || v != tc[1] {
			t.Fatalf("terms %q, %v", v, err)
		}
	}
}
