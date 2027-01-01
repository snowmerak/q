package q3

import (
	"context"
	"reflect"
	"testing"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestTrafficWindows(t *testing.T) {
	var traffic Traffic
	start := time.Date(2026, 12, 31, 23, 45, 0, 0, time.FixedZone("KST", 9*3600))
	for i := 0; i < 25; i++ {
		traffic.record(start.Add(time.Duration(i)*time.Hour), func(rows *[]Metric) {
			if *rows == nil {
				*rows = []Metric{{Kind: "chat", Model: "demo"}}
			}
			(*rows)[0].Calls++
		})
	}
	if len(traffic.Hourly) != 24 || traffic.Hourly[start.Unix()/3600] != nil || len(traffic.Daily) != 2 || traffic.Daily["2026-12-31"][0].Calls != 1 || traffic.Daily["2027-01-01"][0].Calls != 24 {
		t.Fatal("unexpected traffic boundaries", traffic)
	}
}

func TestTrafficTotalsAndSessionDeletion(t *testing.T) {
	l := testLoop(t)
	m := meter{l.Agent, l.Session}
	m.add("chat", "a", time.Now(), llm.UsageCounts{Input: new(120), Output: new(30), CacheRead: new(75)}.Normalize(), nil)
	m.add("chat", "a", time.Now(), llm.Usage{}, context.Canceled)
	m.add("review", "a", time.Now(), llm.Usage{PromptTokens: 10}, nil)
	if err := l.Agent.DeleteSession(l.Session.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.State.Save(); err != nil {
		t.Fatal(err)
	}
	state, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a := state.Agents[0]
	if len(a.Sessions) != 0 || len(a.Traffic.Hourly) == 0 || len(a.Traffic.Daily) == 0 || len(a.Usage) != 2 {
		t.Fatal("lost usage")
	}
	for _, rows := range a.Traffic.Daily {
		if !reflect.DeepEqual(rows, a.Usage) {
			t.Fatal("bad daily totals", rows)
		}
	}
	for _, rows := range a.Traffic.Hourly {
		if !reflect.DeepEqual(rows, a.Usage) {
			t.Fatal("bad hourly totals", rows)
		}
	}
}
