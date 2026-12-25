//go:build legacy_parked && (gelt_stage1_persistent_prepare && gelt_stage1_offline_prepare)

package aistage1

import "context"

// A mixed build can never prepare either destination, even after pinning.
func Prepare(context.Context) (Result, error) {
	return Result{Status: "disabled"}, ErrDisabled
}
