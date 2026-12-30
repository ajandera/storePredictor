package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/google/uuid"
)

type fakeSource struct {
	accounts []rdbsClientInfo.Accounts
	orders   map[string][]rdbsClientInfo.Orders
	plans    map[string]rdbsClientInfo.Plan
	stores   map[string][]rdbsClientInfo.Stores
}

func (f fakeSource) GetAccounts() []rdbsClientInfo.Accounts             { return f.accounts }
func (f fakeSource) GetAccountOrders(id string) []rdbsClientInfo.Orders { return f.orders[id] }
func (f fakeSource) GetPlanById(id string) rdbsClientInfo.Plan          { return f.plans[id] }
func (f fakeSource) GetPlans() []rdbsClientInfo.Plan {
	var out []rdbsClientInfo.Plan
	for _, p := range f.plans {
		out = append(out, p)
	}
	return out
}
func (f fakeSource) GetStoresByAccount(id string) []rdbsClientInfo.Stores { return f.stores[id] }

func TestProduceContinuesAfterPublishError(t *testing.T) {
	paid, free := uuid.New(), uuid.New()
	a1, a2, a3 := uuid.New(), uuid.New(), uuid.New()
	src := fakeSource{
		accounts: []rdbsClientInfo.Accounts{{Id: a1}, {Id: a2}, {Id: a3}},
		orders:   map[string][]rdbsClientInfo.Orders{a1.String(): {{PlanRefer: paid.String()}}},
		plans: map[string]rdbsClientInfo.Plan{
			paid.String(): {Enabled: true},
			free.String(): {Enabled: true, Free: true},
		},
		stores: map[string][]rdbsClientInfo.Stores{
			a1.String(): {{Id: uuid.New()}, {Id: uuid.New()}, {Id: uuid.New(), Offline: true}},
			a2.String(): {{Id: uuid.New()}}, // no order -> free plan
		},
	}
	var sent []map[string]interface{}
	calls := 0
	publish := func(b []byte) error {
		calls++
		if calls == 1 {
			return errors.New("temporary")
		}
		var m map[string]interface{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, m)
		return nil
	}
	now := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	queued, failed := produce(src, publish, now)
	if queued != 2 || failed != 1 {
		t.Fatalf("want 2 queued and 1 failed, got %d / %d", queued, failed)
	}
	if sent[1]["plan"] != true || sent[0]["plan"] != false {
		t.Fatalf("plan flag wrong: %v", sent)
	}
	if sent[0]["d0"] != "2026-12-01T02:00:00Z" {
		t.Fatalf("d0 must be yesterday, got %v", sent[0]["d0"])
	}
}

func TestSchedule(t *testing.T) {
	h, m, err := parseScheduleAt("02:30")
	if err != nil || h != 2 || m != 30 {
		t.Fatalf("parse: %d %d %v", h, m, err)
	}
	for _, bad := range []string{"", "2", "25:00", "aa:bb", "1:2:3"} {
		if _, _, err := parseScheduleAt(bad); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	if got := nextRun(now, 2, 30); !got.Equal(time.Date(2026, 12, 2, 2, 30, 0, 0, time.UTC)) {
		t.Fatalf("past time today must run tomorrow, got %v", got)
	}
	if got := nextRun(now, 4, 0); !got.Equal(time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)) {
		t.Fatalf("future time today must run today, got %v", got)
	}
}
