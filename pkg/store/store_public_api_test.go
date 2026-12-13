package store_test

import (
	"reflect"
	"testing"

	"gelt/pkg/store"
)

func TestStoreDoesNotExposeWritableDatabaseHandleOrAISettlementWriter(t *testing.T) {
	storeType := reflect.TypeOf((*store.Store)(nil))
	if _, ok := storeType.MethodByName("DB"); ok {
		t.Fatal("Store exposes a raw database handle")
	}
	for _, name := range []string{"RecordAIUsage", "RecordValidatedAIUsage", "ReconcileAIUsage"} {
		if _, ok := storeType.MethodByName(name); ok {
			t.Fatalf("Store exposes an AI settlement method: %s", name)
		}
	}
}
