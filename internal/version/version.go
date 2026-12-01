package version

// Version, Commit, and BuildDate are overridden at build time via -ldflags.
var (
	Version   = "dev"
	Commit    = ""
	BuildDate = ""
)
