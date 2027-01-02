// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/otfabric/ethernetipctl/internal/errs"
)

// routeEnv is the environment variable of --route (config.RouteConfig).
const routeEnv = "ETHERNETIPCTL_ROUTE"

// routeOnlyFromFlag is the annotation that RouteFromFlagOnly leaves for RequireRouteChoice.
const routeOnlyFromFlag = "route-only-from-flag"

// RouteFromFlagOnly makes --route of cmd, a command that changes a device, a flag of the
// command line only: the default ETHERNETIPCTL_ROUTE gave it when the flags were registered
// is cleared, its help no longer names the variable, which the reading commands go on using,
// and RequireRouteChoice refuses the command without a choice. Call it after the flags are
// registered.
func RouteFromFlagOnly(cmd *cobra.Command) {
	f := cmd.Flags().Lookup("route")
	if f == nil {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[routeOnlyFromFlag] = "true"
	_ = f.Value.Set("")
	f.DefValue = ""
	f.Usage = strings.TrimSuffix(f.Usage, " [env: "+routeEnv+"]") + " (only from the command line: a change does not take " + routeEnv + ")"
}

// FromVariable returns variable when it gives flag of cmd its value, and "" otherwise.
func FromVariable(cmd *cobra.Command, flag, variable string) string {
	if os.Getenv(variable) == "" || cmd.Flags().Changed(flag) {
		return ""
	}
	return variable
}

// RequireRouteChoice refuses cmd, a command of RouteFromFlagOnly, when ETHERNETIPCTL_ROUTE is
// set and --route is not given: a change must neither follow the variable in silence nor
// reach the host itself where the device behind it was meant. --route, also an empty one, is
// the choice. Every other command passes.
func RequireRouteChoice(cmd *cobra.Command) error {
	r := strings.TrimSpace(os.Getenv(routeEnv))
	if r == "" || cmd.Annotations[routeOnlyFromFlag] == "" || cmd.Flags().Changed("route") {
		return nil
	}
	return errs.InvalidInput(errs.CodeInvalidFlagCombination, fmt.Sprintf(
		"%s=%s is set and --route is not given: %s takes its route only from --route; give --route %s, or --route= for the host itself", routeEnv, r, strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" "), r), nil)
}
