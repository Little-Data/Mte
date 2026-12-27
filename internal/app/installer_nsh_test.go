package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsInstallerIncludeScript(t *testing.T) {
	path := filepath.Join("..", "..", "packaging", "windows", "installer.nsh")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	// NSIS reads included scripts without a UTF-8 BOM using the host ANSI code page,
	// which corrupts Simplified Chinese LangStrings on English Windows CI runners.
	utf8BOM := []byte{0xEF, 0xBB, 0xBF}
	if !bytes.HasPrefix(raw, utf8BOM) {
		t.Fatalf("%s must start with a UTF-8 BOM for NSIS Unicode builds", path)
	}
	script := string(bytes.TrimPrefix(raw, utf8BOM))

	for _, want := range []string{
		`!include "nsDialogs.nsh"`,
		`!macro customInit`,
		`StrCpy $MteInstallAddToPath "${BST_CHECKED}"`,
		`StrCpy $MteInstallContextMenu "${BST_CHECKED}"`,
		`StrCpy $MteInstallFileAssociations "${BST_UNCHECKED}"`,
		`!macro customPage`,
		`!macro customPageLeave`,
		`!macro customShouldRegisterFileAssociations skipLabel`,
		`StrCmp $MteInstallFileAssociations "${BST_CHECKED}" 0 ${skipLabel}`,
		`!macro customInstall`,
		`${If} $MteInstallAddToPath == ${BST_CHECKED}`,
		`${If} $MteInstallContextMenu == ${BST_CHECKED}`,
		`!macro customUnInstall`,
		`ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-path'`,
		`ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-context-menu'`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("%s missing expected line/macro %q", path, want)
		}
	}

	for _, key := range []string{
		"MTE_TASKS_TITLE",
		"MTE_TASKS_SUBTITLE",
		"MTE_TASKS_INTRO",
		"MTE_TASK_ADD_PATH",
		"MTE_TASK_CONTEXT_MENU",
		"MTE_TASK_FILE_ASSOC",
		"MTE_TASK_FILE_ASSOC_HINT",
	} {
		for _, lang := range []string{"${LANG_SIMPCHINESE}", "${LANG_ENGLISH}"} {
			decl := "LangString " + key + " " + lang + " "
			if !strings.Contains(script, decl) {
				t.Errorf("%s missing %q", path, decl)
			}
		}
	}

	// Unchecking options during reinstall must skip registration without deleting existing settings.
	installIdx := strings.Index(script, "!macro customInstall")
	uninstallIdx := strings.Index(script, "!macro customUnInstall")
	if installIdx < 0 || uninstallIdx < 0 || uninstallIdx <= installIdx {
		t.Fatalf("expected customInstall before customUnInstall")
	}
	installSection := script[installIdx:uninstallIdx]
	if strings.Contains(installSection, "--mte-uninstall-") {
		t.Errorf("customInstall must not run uninstall flags when options are unchecked:\n%s", installSection)
	}
}
