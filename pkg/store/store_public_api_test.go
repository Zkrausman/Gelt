package store_test

import (
	"reflect"
	"testing"

	"gelt/pkg/store"
)

func TestStoreDoesNotExposeWritableDatabaseHandleOrCallerReceiptWriter(t *testing.T) {
	storeType := reflect.TypeOf((*store.Store)(nil))
	if _, ok := storeType.MethodByName("DB"); ok {
		t.Fatal("Store exposes a raw database handle")
	}
	if _, ok := storeType.MethodByName("RecordAIUsage"); ok {
		t.Fatal("Store exposes the unrestricted caller-supplied AI receipt writer")
	}
	method, ok := storeType.MethodByName("RecordValidatedAIUsage")
	if !ok {
		t.Fatal("Store is missing the validated completion transition")
	}
	if got := method.Type.In(2).PkgPath(); got != "gelt/internal/aiusage" {
		t.Fatalf("validated completion argument package=%q, want internal module type", got)
	}
}
