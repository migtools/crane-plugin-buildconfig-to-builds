package main

import (
	"fmt"
	"os"

	"github.com/migtools/crane-plugin-buildconfig-to-builds/buildconfig"

	"github.com/konveyor/crane-lib/transform/cli"
	"github.com/sirupsen/logrus"
)

func main() {
	// --report <dir> prints the batch conversion summary for a crane apply
	// output directory and exits. Crane never uses this mode: it execs the
	// binary with no arguments, which falls through to the plugin protocol
	// below unchanged.
	if len(os.Args) > 1 && os.Args[1] == "--report" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: crane-plugin-buildconfig-to-builds --report <crane-apply-output-dir>")
			os.Exit(2)
		}
		if err := buildconfig.RunReport(os.Args[2], os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "report failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	plugin := &buildconfig.BuildConfigTransformPlugin{
		Log: logrus.New(),
	}
	meta := plugin.Metadata()
	cli.RunAndExit(cli.NewCustomPlugin(meta.Name, buildconfig.PluginVersion, meta.OptionalFields, plugin.Run))
}
