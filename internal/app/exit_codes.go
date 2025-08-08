package app

// WARN: Order is matter, append only
const (
	ExitOK = iota
	ExitGeneralError
	ExitStartupCheckFailure
	ExitUpdateCommandExecutionFailure
	ExitHealthMonitoringFailure
	ExitTrafficShiftRollbackFailure
)
