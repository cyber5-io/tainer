package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/cyber5-io/tainer/pkg/tainer/tui"
)

// confirm prints question + " [y/N] " and reports whether the answer was
// y or yes. Anything else, including EOF, is no. Pass a *bufio.Reader
// to ask several questions in a row: it is reused, so buffered answers
// for later prompts aren't lost.
func confirm(in io.Reader, out io.Writer, question string) bool {
	fmt.Fprintf(out, "%s [y/N] ", question)
	br, ok := in.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(in)
	}
	line, _ := br.ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// typedNameAsk is the tail of the typed-name prompt: what typing the name
// will wipe. The database clause appears only when the pod has one.
func typedNameAsk(hasDB bool) string {
	if hasDB {
		return " to wipe everything tainer put in this folder, your database included: "
	}
	return " to wipe everything tainer put in this folder: "
}

// confirmTypedName prompts the user to type the project name to confirm an
// irreversible wipe. Renders with the brand prompt mark when the output mode
// permits color, otherwise falls back to plain text so non-TTY paths (CI,
// scripts) still get a coherent prompt. Returns true iff the user typed the
// name verbatim. delete's nuke tier uses it.
func confirmTypedName(name string, outMode tui.OutputMode, hasDB bool) bool {
	if outMode == tui.ModeStyled {
		bold := lipgloss.NewStyle().Bold(true)
		fmt.Print(tui.PromptMark() + "Type " + bold.Render(name) + typedNameAsk(hasDB))
	} else {
		fmt.Printf("Type %q%s", name, typedNameAsk(hasDB))
	}
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line) == name
}
