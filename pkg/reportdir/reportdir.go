// Package reportdir defines the bounded local report bundle format.
package reportdir

import "errors"

const (
	OptionsChainMaxBytes = 4 << 20
	RiskReportMaxBytes   = 1 << 20
	StressTestMaxBytes   = 8 << 20
	ShadowStatusMaxBytes = 1 << 20
	MaxDirectoryEntries  = 4096
	MaxTotalReportBytes  = OptionsChainMaxBytes + RiskReportMaxBytes + StressTestMaxBytes + ShadowStatusMaxBytes
	MaxBundleBytes       = 32 << 20
)

var (
	ErrInvalidDirectory = errors.New("invalid report directory")
	ErrUnsafeEntry      = errors.New("unsafe report entry")
	ErrTooLarge         = errors.New("report size limit exceeded")
	ErrUnsupported      = errors.New("secure local report scanning requires Linux")
)

type ReportFile struct {
	FileName string `json:"file_name"`
	JSON     string `json:"json"`
}

type bundle struct {
	SchemaVersion int          `json:"schema_version"`
	Reports       []ReportFile `json:"reports"`
}

var allowedFiles = map[string]int64{
	"options-chain.json": OptionsChainMaxBytes,
	"risk-report.json":   RiskReportMaxBytes,
	"stress-test.json":   StressTestMaxBytes,
	"shadow-status.json": ShadowStatusMaxBytes,
}
