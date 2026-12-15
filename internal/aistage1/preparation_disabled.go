//go:build !linux || !gelt_stage1_offline_prepare

package aistage1

import "context"

const preparationOnly = false

// Prepare has no target in an ordinary build.
func Prepare(context.Context) (Result, error) {
	return Result{Status: "disabled"}, ErrDisabled
}
