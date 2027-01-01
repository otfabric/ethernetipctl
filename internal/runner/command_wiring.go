// SPDX-License-Identifier: MIT

package runner

import (
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/spf13/cobra"
)

// invalidEnvironment is the annotation of a command with a malformed environment variable: its
// error.
const invalidEnvironment = "invalid-environment"

// RegisterCommandCfg runs [config.LoadFromEnv] and [config.RegisterFlags] for the
// flags of one command, then the optional hooks (extra completions, required flags, etc.).
// A malformed variable is kept for [EnvironmentError].
func RegisterCommandCfg(cmd *cobra.Command, cfg any, hooks ...func(*cobra.Command)) {
	loadEnvironment(cmd, cfg)
	config.RegisterFlags(cmd, cfg)
	for _, h := range hooks {
		if h != nil {
			h(cmd)
		}
	}
}

// RegisterPersistentCfg is [RegisterCommandCfg] for the flags that every command below cmd has.
func RegisterPersistentCfg(cmd *cobra.Command, cfg any) {
	loadEnvironment(cmd, cfg)
	config.RegisterFlagSet(cmd.PersistentFlags(), cfg)
}

func loadEnvironment(cmd *cobra.Command, cfg any) {
	if err := config.LoadFromEnv(cfg); err != nil {
		annotate(cmd, invalidEnvironment, err.Error())
	}
}

// EnvironmentError returns the error of the first command of the tree of root that has a
// malformed environment variable.
func EnvironmentError(root *cobra.Command) error {
	if msg := root.Annotations[invalidEnvironment]; msg != "" {
		return errs.InvalidInput(errs.CodeInvalidInput, msg, nil)
	}
	for _, c := range root.Commands() {
		if err := EnvironmentError(c); err != nil {
			return err
		}
	}
	return nil
}

func annotate(cmd *cobra.Command, key, value string) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[key] = value
}
