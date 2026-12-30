package main

import (
	"errors"
	"testing"

	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/google/uuid"
)

type fakeSource struct {
	accounts []rdbsClientInfo.Accounts
	stores   map[string][]rdbsClientInfo.Stores
}

func (f fakeSource) GetAccounts() []rdbsClientInfo.Accounts               { return f.accounts }
func (f fakeSource) GetStoresByAccount(id string) []rdbsClientInfo.Stores { return f.stores[id] }

func TestProduceContinuesAfterPublishError(t *testing.T) {
	a := uuid.New()
	src := fakeSource{
		accounts: []rdbsClientInfo.Accounts{{Id: a}},
		stores:   map[string][]rdbsClientInfo.Stores{a.String(): {{Id: uuid.New()}, {Id: uuid.New()}, {Id: uuid.New()}}},
	}
	calls := 0
	queued, failed := produce(src, func([]byte) error {
		calls++
		if calls == 2 {
			return errors.New("temporary")
		}
		return nil
	})
	if queued != 2 || failed != 1 {
		t.Fatalf("want 2 queued and 1 failed, got %d / %d", queued, failed)
	}
}
