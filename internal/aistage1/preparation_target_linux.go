//go:build legacy_parked && (gelt_stage1_persistent_prepare && !gelt_stage1_offline_prepare)

package aistage1

import (
	"context"
	"os"
)

func Prepare(ctx context.Context) (Result, error) {
	pin := reviewedParent()
	if reviewedApproval() != (approval{}) || !pin.selected() {
		return Result{Status: "disabled"}, ErrDisabled
	}
	return preparePersistent(ctx, pin, (*os.File).Sync)
}
