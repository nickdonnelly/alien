package main

// Regression tests for the picker's edit action: a change saved from the
// picker must be live in the shell that opened it, not just in new shells.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pickerEnv extends shellEnv with a fake fzf that reports ctrl-e on "perseus"
// and an editor that rewrites the alias's command from "old" to "new".
func pickerEnv(t *testing.T, home string) []string {
	t.Helper()
	bin := t.TempDir()
	for name, script := range map[string]string{
		"fzf":         "#!/bin/sh\ncat >/dev/null\nprintf 'ctrl-e\\nperseus\\tperseus\\n'\n",
		"fake-editor": "#!/bin/sh\nsed 's/ran-old/ran-new/' \"$1\" >\"$1.new\" && mv \"$1.new\" \"$1\"\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := shellEnv(home)
	for i, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			env[i] = "PATH=" + bin + ":" + strings.TrimPrefix(e, "PATH=")
		}
	}
	return append(env, "VISUAL=fake-editor", "EDITOR=fake-editor")
}

func TestPickerEditReloadsAliasInCurrentShell(t *testing.T) {
	for _, tc := range []struct {
		shell string
		args  []string
	}{
		{"zsh", []string{"-f", "-i"}},
		{"bash", []string{"--norc", "-i"}},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			shell, err := exec.LookPath(tc.shell)
			if err != nil {
				t.Skip(tc.shell + " not installed")
			}
			home := shellHome(t)
			mustRun(t, home, "", "perseus", "-c", "echo ran-old")

			// The markers are split in the script so that echoed input can't
			// be mistaken for the alias's output.
			script := `eval "$(alien init ` + tc.shell + `)"
echo BEF""ORE; perseus
a
echo AFT""ER; perseus
exit
`
			out := runHookedShell(t, shell, tc.args, pickerEnv(t, home), script)

			_, rest, ok := strings.Cut(out, "BEFORE")
			before, after, ok2 := strings.Cut(rest, "AFTER")
			if !ok || !ok2 {
				t.Fatalf("markers missing from output:\n%s", out)
			}
			if !strings.Contains(before, "ran-old") {
				t.Errorf("alias didn't run before the edit:\n%s", out)
			}
			if !strings.Contains(after, "ran-new") || strings.Contains(after, "ran-old") {
				t.Errorf("edited alias not live in the current shell:\n%s", out)
			}
		})
	}
}

// Names that are deleted, renamed or disabled must stop working in the shell
// that made the change, without touching aliases Alien doesn't own.
func TestRemovedAliasesAreUnsetInCurrentShell(t *testing.T) {
	for _, tc := range []struct {
		shell string
		args  []string
	}{
		{"zsh", []string{"-f", "-i"}},
		{"bash", []string{"--norc", "-i"}},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			shell, err := exec.LookPath(tc.shell)
			if err != nil {
				t.Skip(tc.shell + " not installed")
			}
			home := shellHome(t)
			for _, name := range []string{"deleted", "disabled", "renamed", "kept"} {
				mustRun(t, home, "", name, "-c", "echo "+name)
			}
			env := append(pickerEnv(t, home), "VISUAL=sed -i.bak 's/^name:.*/name: newname/'")

			// is_set prints "<name>:yes" or "<name>:no", which never appears in
			// the script itself.
			// Loading under nounset guards against bash 3.2's empty-array errors.
			script := `alias mine='echo mine'
set -u
eval "$(alien init ` + tc.shell + `)"
set +u
is_set() { if alias "$1" >/dev/null 2>&1; then echo "$1:yes"; else echo "$1:no"; fi; }
is_set deleted
alien delete -f deleted
alien disable disabled
alien edit renamed
echo CHAN""GED
for n in deleted disabled renamed newname kept mine; do is_set $n; done
alien enable disabled
echo ENAB""LED
is_set disabled
exit
`
			out := runHookedShell(t, shell, tc.args, env, script)

			before, rest, ok := strings.Cut(out, "CHANGED")
			changed, enabled, ok2 := strings.Cut(rest, "ENABLED")
			if !ok || !ok2 {
				t.Fatalf("markers missing from output:\n%s", out)
			}
			if !strings.Contains(before, "deleted:yes") {
				t.Errorf("alias not loaded at startup:\n%s", out)
			}
			for _, want := range []string{"deleted:no", "disabled:no", "renamed:no", "newname:yes", "kept:yes", "mine:yes"} {
				if !strings.Contains(changed, want) {
					t.Errorf("missing %q after the changes:\n%s", want, out)
				}
			}
			if !strings.Contains(enabled, "disabled:yes") {
				t.Errorf("re-enabled alias not restored:\n%s", out)
			}
		})
	}
}
