// Package version 保存构建版本信息，可通过 -ldflags 注入。
package version

var (
	Version   = "1.0.0"
	GitCommit = "dev"
	BuildTime = "unknown"
)

func String() string {
	return Version + " (" + GitCommit + ", built " + BuildTime + ")"
}
