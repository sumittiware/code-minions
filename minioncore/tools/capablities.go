package tools

type Capability string

const (
	CapReadFile  Capability = "read_file"
	CapWriteFile Capability = "write_file"
	CapRunTests  Capability = "run_tests"
	CapBuild     Capability = "build"
	// CapInstallDeps is separate from CapBuild because dependency installation is
	// the one step granted network access; keeping it distinct means only the node
	// that needs that reach can obtain it.
	CapInstallDeps Capability = "install_deps"
	CapGitDiff     Capability = "git_diff"
	CapGitWrite    Capability = "git_write"
	CapCreatePR    Capability = "create_pr"
	CapRepoClone   Capability = "repo_clone"
	CapRepoMap     Capability = "repo_map"
)
