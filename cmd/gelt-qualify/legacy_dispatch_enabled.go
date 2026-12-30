//go:build legacy_batches

package main

const legacyBatchTags = "legacy_batches"

// Keep the original selector priority, including malformed invocations
// that must be intercepted before positional packet reads.
func dispatchLegacy(args []string) (int, bool) {
	if batch50Requested(args) {
		return batch50(args), true
	}
	if batch49Requested(args) {
		return batch49(args), true
	}
	if batch48Requested(args) {
		return batch48(args), true
	}
	if batch46Requested(args) {
		return batch46(args), true
	}
	if batch45Requested(args) {
		return batch45(args), true
	}
	if sizingRequested(args) {
		return cryptoSizing(args), true
	}
	if vetoCrisisRequested(args) {
		return vetoCrisisScreen(args), true
	}
	if compressionRequested(args) {
		return cryptoCompression(args), true
	}
	if weeklyRequested(args) {
		return weeklyCadence(args), true
	}
	if shyRequested(args) {
		return shyCarryScreen(args), true
	}
	if overlayRequested(args) {
		return combinedOverlay(args), true
	}
	if crisisRequested(args) {
		return crisisScreen(args), true
	}
	if len(args) != 0 {
		switch args[0] {
		case "-crypto-washout-screen":
			return washoutScreen(args[1:]), true
		case "-capped-core-ablation":
			return cappedCoreAblation(args[1:]), true
		case "-voltarget-stress":
			return volTargetStress(args[1:]), true
		case "-plateau-120d", "-plateau-signedvar", "-plateau-conjunction":
			return plateau(args[0], args[1:]), true
		}
	}
	return 0, false
}
