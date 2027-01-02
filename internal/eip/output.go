// SPDX-License-Identifier: MIT

package eip

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/otfabric/ethernetipctl/internal/errs"
)

// link is os.Link, but in a test: a file system without hard links.
var link = os.Link

// writeFile writes a new file for the user only (0600). The content goes to a temporary file
// beside path, which then takes the name in one step: whoever opens path sees the old file
// or the complete new one, and an error leaves the old one as it was.
//
// Without force the step fails when the name exists by then. With force it replaces the
// name and never writes into the file that had it: what a symbolic link leads to, or
// another hard link of that file, keeps its content.
func writeFile(path string, write func(io.Writer) error, force bool) error {
	if st, err := os.Stat(path); force && err == nil && !st.Mode().IsRegular() && !st.IsDir() {
		return writeDevice(path, write)
	}
	if _, err := os.Lstat(path); !force && err == nil {
		return errExists(path, os.ErrExist)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ethernetipctl-*.tmp") // 0600
	if err != nil {
		return errs.Output(errs.CodeOutputFileCreateFailed, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := fill(tmp, write); err != nil {
		return err
	}
	if force {
		if err := os.Rename(tmp.Name(), path); err != nil {
			return errs.Output(errs.CodeOutputFileCreateFailed, err)
		}
		return nil
	}
	switch err := link(tmp.Name(), path); {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrExist):
		return errExists(path, err)
	default:
		return createFile(path, write)
	}
}

// checkNew refuses an output that exists, or that has no directory, before anything is done
// for it. writeFile looks again when it writes.
func checkNew(path string, force bool) error {
	if _, err := os.Lstat(path); !force && err == nil {
		return errExists(path, os.ErrExist)
	}
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return errs.Output(errs.CodeOutputFileCreateFailed, fmt.Errorf("%s is a directory", path))
	}
	if st, err := os.Stat(filepath.Dir(path)); err != nil {
		return errs.Output(errs.CodeOutputFileCreateFailed, err)
	} else if !st.IsDir() {
		return errs.Output(errs.CodeOutputFileCreateFailed, fmt.Errorf("%s is no directory", filepath.Dir(path)))
	}
	return nil
}

func errExists(path string, err error) error {
	return errs.InvalidInput(errs.CodeOutputFileCreateFailed, fmt.Sprintf("%s exists: pass --force to overwrite it", path), err)
}

// createFile writes a new file on a file system without hard links, such as FAT. It fails
// for a name that exists as well, but the file is visible before it is complete.
func createFile(path string, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	switch {
	case errors.Is(err, os.ErrExist):
		return errExists(path, err)
	case err != nil:
		return errs.Output(errs.CodeOutputFileCreateFailed, err)
	}
	if err := fill(f, write); err != nil {
		_ = os.Remove(path) // the part of a file that this call created
		return err
	}
	return nil
}

// writeDevice writes to what is no file and is not replaced: a pipe, /dev/stdout.
func writeDevice(path string, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return errs.Output(errs.CodeOutputFileCreateFailed, err)
	}
	err = write(f)
	if err := errors.Join(err, f.Close()); err != nil {
		return errs.Output(errs.CodeOutputFileWriteFailed, err)
	}
	return nil
}

// fill writes the content to a new file and closes it, once it is on the disk.
func fill(f *os.File, write func(io.Writer) error) error {
	err := write(f)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return errs.Output(errs.CodeOutputFileWriteFailed, err)
	}
	return nil
}
