package device

import (
	"strings"
	"testing"
)

func TestCommandLine(t *testing.T) {
	got := CommandLine([]string{"adb", "-s", "emulator-5554", "shell", "su -c 'id -u'", ""})
	want := `adb -s emulator-5554 shell "su -c 'id -u'" ""`
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	got = CommandLine([]string{`C:\Program Files\emulator.exe`, "-avd", "A", `say "hi"`})
	want = `"C:\Program Files\emulator.exe" -avd A "say \"hi\""`
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestLogOutputCaps(t *testing.T) {
	var b strings.Builder
	logOutput(&b, strings.Repeat("x\n", maxLogLines+5))
	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	if len(lines) != maxLogLines+1 || !strings.Contains(lines[maxLogLines], "5 more lines") {
		t.Fatalf("unexpected output:\n%s", b.String())
	}
	b.Reset()
	logOutput(&b, "\n  \n")
	if b.Len() != 0 {
		t.Fatalf("blank output should log nothing, got %q", b.String())
	}
}
