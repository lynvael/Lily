package app

// SetBeforeTerminalClaimHookForTest installs a hook that runs before a reply
// claims its terminal outcome; tests use it to pause between a completed round
// and the terminal decision.
func SetBeforeTerminalClaimHookForTest(s *Service, hook func()) {
	s.beforeTerminalClaim = hook
}
