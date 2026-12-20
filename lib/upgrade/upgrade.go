package upgrade

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/lockfile"
)

var nixBuild string

func executable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func Disabled() bool {
	if nixBuild == "true" {
		return true
	}
	path, err := executable()
	return err != nil || strings.HasPrefix(path, "/nix/store/")
}

func Register(root *cobra.Command) {
	if Disabled() {
		return
	}
	root.AddCommand(&cobra.Command{
		Use: "upgrade", Short: "Update this tool from GitHub Releases",
		Args: cobra.NoArgs, RunE: run,
	})
}

func run(cmd *cobra.Command, _ []string) error {
	root := cmd.Root()
	tool, current := root.Name(), root.Version
	if !versioned(current) {
		return errors.New("upgrade requires a versioned release build")
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
	defer cancel()
	tag, err := latest(ctx)
	if err != nil {
		return err
	}
	if !newer(tag, current) {
		cmd.Printf("%s %s is up to date\n", tool, current)
		return nil
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	archive, err := download(cmd.Context(), tool, tag)
	if err != nil {
		return err
	}
	defer os.Remove(archive)
	pending, err := install(exe, tool, archive)
	if err != nil {
		return fmt.Errorf("upgrade %s: %w", tool, err)
	}
	if pending {
		cmd.Printf("%s %s staged; installation will run after exit\n", tool, tag)
	} else {
		cmd.Printf("Updated %s: %s -> %s\n", tool, current, tag)
	}
	return nil
}

const checkArg = "__agent_tools_check_release"

// Dispatch the short-lived child before CLI configuration can trigger credential lookups.
func CheckRequest(args []string) bool {
	if len(args) != 1 || args[0] != checkArg || Disabled() {
		return false
	}
	if dir, err := os.UserCacheDir(); err == nil {
		refresh(filepath.Join(dir, "agent-tools", "latest"))
	}
	return true
}

func Notify(root *cobra.Command) {
	if Disabled() || !versioned(root.Version) || !interactive(os.Args[1:]) {
		return
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	path := filepath.Join(dir, "agent-tools", "latest")
	notifyCached(root, path)
	if !fresh(path) {
		startCheck()
	}
}

func notifyCached(root *cobra.Command, path string) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed name in the user's cache
	tag := string(data)
	if err == nil && newer(tag, root.Version) {
		fmt.Fprintf(root.ErrOrStderr(), "A new version of %s is available: %s -> %s\nRun '%s upgrade' to update.\n", root.Name(), root.Version, tag, root.Name())
	}
}

func startCheck() {
	exe, err := executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, checkArg) // #nosec G204 -- own executable and constant argument
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

func interactive(args []string) bool {
	if !term.IsTerminal(int(os.Stderr.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return false
	}
	return !slices.ContainsFunc(args, func(arg string) bool {
		switch arg {
		case "upgrade", "completion", "__complete", "__completeNoDesc", "--version", "version":
			return true
		}
		return false
	})
}

func fresh(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	age := time.Since(info.ModTime())
	return age >= 0 && age < 24*time.Hour
}

func refresh(path string) {
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	lock, err := lockfile.Acquire(path, 0)
	if err != nil {
		return
	}
	defer func() { _ = lock.Unlock() }()
	if fresh(path) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Cache failed attempts too, so offline usage does not retry on every invocation.
	tag, _ := latest(ctx)
	f, err := os.CreateTemp(filepath.Dir(path), ".latest-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(tag)
	if f.Close() == nil && err == nil {
		_ = os.Rename(f.Name(), path)
	}
}
