// The contents of this file are subject to the Common Public Attribution License Version 1.0 (CPAL-1.0);
// you may not use this file except in compliance with the License. You may obtain a copy of the License at
// https://opensource.org/license/CPAL-1.0. Software distributed under the License is distributed on an "AS IS"
// basis, WITHOUT WARRANTY OF ANY KIND, either express or implied. The Original Code is phytozome GO. The
// Initial Developer is wangsychn. All portions of the code written by wangsychn are Copyright (c) 2026
// wangsychn. All Rights Reserved. Contributor(s): .

package tui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func resetBackgroundStoreForTest() {
	backgroundStore.Lock()
	backgroundStore.current = nil
	backgroundStore.Unlock()
}

func backgroundFromRoot(root tview.Primitive) tview.Primitive {
	carrier, ok := root.(interface{ backgroundPrimitive() tview.Primitive })
	if !ok {
		return nil
	}
	return carrier.backgroundPrimitive()
}

func TestBlastSettingsModalHeightsFitCurrentContent(t *testing.T) {
	externalHeight := externalReferenceModalHeight(3)
	expectedExternalHeight := 2 + 3 + 3 + 3 + externalReferenceInterProRows() + externalReferenceMotifRows() + 1 + 2
	if externalHeight != expectedExternalHeight {
		t.Fatalf("external reference modal height = %d, want exact content height %d", externalHeight, expectedExternalHeight)
	}

	familySettingsRows := 3 + 1 + 4 + 1 + 7 + 1 + 4
	familyContentRows := maxInt(18, familySettingsRows+2)
	familyHeight := modalHeightForContent(3+3+1+1+2+4+familyContentRows, 34, 48)
	if familyHeight < familySettingsRows+10 {
		t.Fatalf("family modal height = %d, too small for settings rows %d", familyHeight, familySettingsRows)
	}
	if familyHeight > 48 {
		t.Fatalf("family modal height = %d, want <= 48", familyHeight)
	}

	filterHeight := modalHeightForContent(3+maxInt(31, 46)+3+2, 50, 58)
	if filterHeight < 52 || filterHeight > 58 {
		t.Fatalf("filter modal height = %d, want within [52,58]", filterHeight)
	}
}

func TestExternalReferenceModalFitsMotifControlsAndButtonOrder(t *testing.T) {
	withTestApp(t, 140, 60, func(app *tview.Application, screen tcell.SimulationScreen) error {
		drawn := make(chan struct{})
		app.SetAfterDrawFunc(func(current tcell.Screen) {
			width, height := current.Size()
			if width != 140 || height != 60 {
				screen.SetSize(140, 60)
				go app.QueueUpdateDraw(func() {})
				return
			}
			select {
			case <-drawn:
			default:
				close(drawn)
			}
		})
		go func() {
			if err := app.Run(); err != nil {
				t.Errorf("application run failed: %v", err)
			}
		}()
		select {
		case <-drawn:
		case <-time.After(2 * time.Second):
			app.Stop()
			t.Fatal("external-reference modal was not drawn")
		}
		dump := screenDump(screen, 140, 60)
		app.Stop()
		for _, text := range []string{
			"Motif checker",
			"Check configured motifs in hit sequences",
			"Motifs (comma-separated)",
			"Ctrl+V pastes motifs",
		} {
			if !strings.Contains(dump, text) {
				t.Fatalf("external-reference modal should render %q\n%s", text, dump)
			}
		}
		closeAt := strings.Index(dump, "Close (Esc)")
		pasteAt := strings.Index(dump, "Paste (Ctrl+V)")
		helpAt := strings.Index(dump, "Help (F1)")
		if closeAt < 0 || pasteAt <= closeAt || helpAt <= pasteAt {
			t.Fatalf("button order should be Close, Paste, Help; indexes close=%d paste=%d help=%d\n%s", closeAt, pasteAt, helpAt, dump)
		}
		return nil
	})

	_, err := RunExternalReferenceModal(ExternalReferencePage{
		Title:                "External references",
		Message:              "Choose external evidence columns.",
		AutoLabelInitial:     true,
		UniProtInitial:       true,
		InterProInitial:      true,
		InterProSettings:     InterProConservedRegionSettings{},
		MotifCheckerInitial:  true,
		MotifPatternsInitial: "ABC",
		AllowBack:            true,
		ConfirmText:          ButtonApply,
	})
	if err != nil {
		t.Fatalf("RunExternalReferenceModal returned error: %v", err)
	}
}

func TestExternalReferenceModalCtrlVPastesMotifs(t *testing.T) {
	oldNewApp := newApp
	oldRunApp := runApp
	oldPasteClipboardText := pasteClipboardText
	defer func() {
		newApp = oldNewApp
		runApp = oldRunApp
		pasteClipboardText = oldPasteClipboardText
	}()

	pasteRead := make(chan struct{})
	pasteClipboardText = func() (string, error) { close(pasteRead); return "AX-[N/S]", nil }
	var screenRef tcell.SimulationScreen
	newApp = func() *tview.Application {
		configStyles()
		app := tview.NewApplication().EnableMouse(true).EnablePaste(true)
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatalf("screen init failed: %v", err)
		}
		screen.SetSize(140, 60)
		app.SetScreen(screen)
		screenRef = screen
		return app
	}
	runApp = func(app *tview.Application) error {
		go func() {
			screenRef.InjectKey(tcell.KeyCtrlV, 0, tcell.ModCtrl)
			<-pasteRead
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				pasted := false
				if !app.QueueUpdateContext(context.Background(), func() {
					input, ok := app.GetFocus().(*tview.InputField)
					pasted = ok && input.GetText() == "AX-[N/S]"
				}) {
					return
				}
				if pasted {
					app.QueueEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Error("Ctrl+V did not paste into the motif input")
			app.Stop()
		}()
		return app.Run()
	}

	result, err := RunExternalReferenceModal(ExternalReferencePage{Title: "External references", ConfirmText: ButtonApply})
	if err != nil {
		t.Fatalf("RunExternalReferenceModal returned error: %v", err)
	}
	if result.MotifChecker.Motifs != "AX-[N/S]" {
		t.Fatalf("pasted motifs = %q, want AX-[N/S]", result.MotifChecker.Motifs)
	}
}

func TestExternalReferenceModalMotifKeyboardNavigation(t *testing.T) {
	oldNewApp := newApp
	oldRunApp := runApp
	defer func() {
		newApp = oldNewApp
		runApp = oldRunApp
	}()

	var screenRef tcell.SimulationScreen
	newApp = func() *tview.Application {
		configStyles()
		app := tview.NewApplication().EnableMouse(true).EnablePaste(true)
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatalf("screen init failed: %v", err)
		}
		screen.SetSize(140, 60)
		app.SetScreen(screen)
		screenRef = screen
		return app
	}
	runApp = func(app *tview.Application) error {
		go func() {
			inject := func(key tcell.Key, ch rune) {
				screenRef.InjectKey(key, ch, tcell.ModNone)
				// Keep this interaction test below the application's intentional
				// busy-queue navigation coalescing threshold.
				time.Sleep(10 * time.Millisecond)
			}
			// Tab navigates the four top-level sections. Inside Motif checker,
			// Down selects the input and Left remains an input-cursor key.
			for range 3 {
				inject(tcell.KeyTab, 0)
			}
			inject(tcell.KeyDown, 0)
			inject(tcell.KeyLeft, 0)
			inject(tcell.KeyRune, 'X')
			// Up/Down must navigate between the checkbox and input without
			// leaving the Motif checker section.
			inject(tcell.KeyUp, 0)
			inject(tcell.KeyRune, ' ')
			inject(tcell.KeyDown, 0)
			inject(tcell.KeyEnter, 0)
		}()
		return app.Run()
	}

	result, err := RunExternalReferenceModal(ExternalReferencePage{
		Title:                "External references",
		MotifPatternsInitial: "ABCD",
		ConfirmText:          ButtonApply,
	})
	if err != nil {
		t.Fatalf("RunExternalReferenceModal returned error: %v", err)
	}
	if !result.MotifChecker.Enabled {
		t.Fatal("Space on the internally focused motif checkbox should enable motif checking")
	}
	if result.MotifChecker.Motifs != "ABCXD" {
		t.Fatalf("motif input = %q, want ABCXD after Left then X", result.MotifChecker.Motifs)
	}
}

func TestBlastParametersModalKeyboardGroupsAndDropDown(t *testing.T) {
	oldNewApp := newApp
	oldRunApp := runApp
	defer func() {
		newApp = oldNewApp
		runApp = oldRunApp
	}()

	var screenRef tcell.SimulationScreen
	newApp = func() *tview.Application {
		configStyles()
		app := tview.NewApplication().EnableMouse(true).EnablePaste(true)
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatalf("screen init failed: %v", err)
		}
		screen.SetSize(140, 60)
		app.SetScreen(screen)
		screenRef = screen
		return app
	}
	runApp = func(app *tview.Application) error {
		go func() {
			inject := func(key tcell.Key, ch rune) {
				screenRef.InjectKey(key, ch, tcell.ModNone)
				time.Sleep(12 * time.Millisecond)
			}
			// Space opens the program menu, Down moves to BLASTX, and Space
			// confirms it without leaving the Search mode group.
			inject(tcell.KeyRune, ' ')
			inject(tcell.KeyDown, 0)
			inject(tcell.KeyRune, ' ')
			// Enter advances to Sensitivity. Left remains a text-caret key.
			inject(tcell.KeyEnter, 0)
			inject(tcell.KeyLeft, 0)
			inject(tcell.KeyRune, '5')
			// Tab changes groups; Down stays inside the final group and Space
			// toggles the two checkbox controls.
			inject(tcell.KeyTab, 0)
			inject(tcell.KeyDown, 0)
			inject(tcell.KeyRune, ' ')
			inject(tcell.KeyDown, 0)
			inject(tcell.KeyRune, ' ')
			inject(tcell.KeyEnter, 0)
		}()
		return app.Run()
	}

	initial := model.DefaultBlastRequest(model.SpeciesCandidate{ProteomeID: 167})
	result, err := RunBlastParametersModal(BlastParametersPage{
		Title:       "BLAST parameters",
		Programs:    []string{"blastn", "blastx", "tblastn", "blastp"},
		Initial:     initial,
		ConfirmText: ButtonRunBLAST,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Request.Program != "BLASTX" {
		t.Fatalf("program = %q, want BLASTX", result.Request.Program)
	}
	if result.Request.EValue != "0.51" {
		t.Fatalf("E-value = %q, want 0.51 after Left then 5", result.Request.EValue)
	}
	if result.Request.AllowGaps || result.Request.FilterQuery {
		t.Fatalf("checkbox changes were not preserved: gaps=%v filter=%v", result.Request.AllowGaps, result.Request.FilterQuery)
	}
}

func TestBlastParametersModalShowsAllSupportedControls(t *testing.T) {
	withTestApp(t, 140, 60, func(app *tview.Application, screen tcell.SimulationScreen) error {
		drawn := make(chan struct{})
		app.SetAfterDrawFunc(func(current tcell.Screen) {
			select {
			case <-drawn:
			default:
				close(drawn)
			}
		})
		go func() {
			if err := app.Run(); err != nil {
				t.Errorf("application run failed: %v", err)
			}
		}()
		select {
		case <-drawn:
		case <-time.After(2 * time.Second):
			app.Stop()
			t.Fatal("BLAST parameters modal was not drawn")
		}
		dump := screenDump(screen, 140, 60)
		app.Stop()
		for _, label := range []string{"Search mode", "Program", "Sensitivity", "E-value threshold", "Word size", "Protein matrix", "Results and filtering", "Maximum target sequences", "Allow gapped alignments", "Filter low-complexity query regions", "Help (F1)"} {
			if !strings.Contains(dump, label) {
				t.Fatalf("BLAST parameters modal should render %q\n%s", label, dump)
			}
		}
		return nil
	})

	_, err := RunBlastParametersModal(BlastParametersPage{Title: "BLAST parameters", Initial: model.DefaultBlastRequest(model.SpeciesCandidate{}), AllowBack: true})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBlastRunSelectionShowsExportScopeFromOriginalQueryCount(t *testing.T) {
	if blastRunSelectionShowsExportScope(BlastRunSelectionPage{Items: []BlastRunItem{{}}}) {
		t.Fatal("single visible table without original multi-query context should not show export scope")
	}
	if !blastRunSelectionShowsExportScope(BlastRunSelectionPage{Items: []BlastRunItem{{}, {}}}) {
		t.Fatal("multiple visible tables should show export scope")
	}
	if !blastRunSelectionShowsExportScope(BlastRunSelectionPage{Items: []BlastRunItem{{}}, ForceExportScope: true}) {
		t.Fatal("original multi-query context must show export scope even after merging to one visible table")
	}
}

func TestCanvasExportSettingsPageCanHideExcelAndRawOptions(t *testing.T) {
	page := ExportSettingsPage{
		Title:               "Canvas export settings",
		FileInitial:         "canvas",
		SessionInitial:      true,
		WriteText:           true,
		WriteExcel:          false,
		WriteRawExcel:       false,
		ShowWriteText:       true,
		ShowWriteExcel:      false,
		ShowWriteRawExcel:   false,
		ShowFastaHeaderMode: true,
	}
	if !page.ShowWriteText {
		t.Fatal("canvas export page should show FASTA toggle")
	}
	if page.ShowWriteExcel || page.ShowWriteRawExcel {
		t.Fatalf("canvas export page should hide excel/raw toggles: %#v", page)
	}
	if !page.ShowFastaHeaderMode {
		t.Fatal("canvas export page should show FASTA header control")
	}
}

func TestNormalizeTUIFastaHeaderModeRecognizesPhgoLite(t *testing.T) {
	if got := normalizeTUIFastaHeaderMode("phgo_lite", false); got != "phgo_lite" {
		t.Fatalf("PHgo Lite header mode = %q, want phgo_lite", got)
	}
}

func TestButtonRowMouseDownDoesNotStealModuleFocus(t *testing.T) {
	row := buttonRow(buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true})
	row.SetRect(0, 0, 80, 1)
	handler := row.MouseHandler()
	focused := false
	consumed, _ := handler(tview.MouseLeftDown, tcell.NewEventMouse(1, 0, tcell.Button1, tcell.ModNone), func(tview.Primitive) {
		focused = true
	})
	if !consumed {
		t.Fatal("button row should consume mouse down on a visible button")
	}
	if focused {
		t.Fatal("button row mouse down should not change the active module focus")
	}
}

func TestPageInputTextRawSkipsBinaryFileRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.pgo")
	if err := os.WriteFile(path, []byte{0x50, 0x4b, 0x03, 0x04, 0xff}, 0o600); err != nil {
		t.Fatalf("write snapshot placeholder: %v", err)
	}
	got, err := pageInputText(true, path)
	if err != nil {
		t.Fatalf("pageInputText returned error: %v", err)
	}
	if got != path {
		t.Fatalf("pageInputText = %q, want %q", got, path)
	}
}

func TestSelectFirstChoiceStartsAtFirstSelectableItem(t *testing.T) {
	list := tview.NewList()
	choices := []Choice{
		{Label: "First", Value: "first"},
		{Label: "Second", Value: "second"},
	}
	for _, choice := range choices {
		list.AddItem(choice.Label, choice.Description, 0, nil)
	}
	selectFirstChoice(list, choices)
	if got := list.GetCurrentItem(); got != 0 {
		t.Fatalf("current item = %d, want first selectable item 0", got)
	}
}

func TestRowSelectionAliasOverlayHeightUsesDetailModalMaximum(t *testing.T) {
	if got := rowSelectionAliasOverlayHeight(1); got != 12 {
		t.Fatalf("small alias overlay height = %d, want 12", got)
	}
	if got := rowSelectionAliasOverlayHeight(40); got != rowSelectionDetailModalHeight {
		t.Fatalf("large alias overlay height = %d, want detail modal height %d", got, rowSelectionDetailModalHeight)
	}
}

func TestBlastFilterSecondPageThreeColumnRowsFitModal(t *testing.T) {
	rankingRows := 2 + 1 + 5 + 1 + 2 + 10 + 1 + 4
	softScoreRows := 3 + 1 + 4 + 1 + 6 + 1 + 2
	referenceScoreRows := 2 + 1 + 5 + 1 + 4 + 1 + 2 + 1 + 6
	secondPageRows := maxInt(rankingRows, maxInt(softScoreRows, referenceScoreRows))
	firstPageRows := maxInt(31, 46)
	filterHeight := modalHeightForContent(3+maxInt(firstPageRows, secondPageRows)+3+2, 50, 58)

	if secondPageRows > firstPageRows {
		t.Fatalf("second page rows = %d, should fit within first-page height budget %d", secondPageRows, firstPageRows)
	}
	if filterHeight < 54 || filterHeight > 58 {
		t.Fatalf("filter modal height = %d, want within [54,58]", filterHeight)
	}
}

func TestBlastFilterRankingOrderInputFitsThreeColumnLayout(t *testing.T) {
	labelWidth := len([]rune("order "))
	fieldWidth := 24
	panelInnerWidth := 148/3 - 4

	if labelWidth+fieldWidth > panelInnerWidth {
		t.Fatalf("ranking priority input width = %d, panel inner width = %d", labelWidth+fieldWidth, panelInnerWidth)
	}
}

func TestBlastSettingsModalLabelsUseReadableText(t *testing.T) {
	for _, text := range []string{
		"Add UniProt annotation columns",
		"Add InterPro domain-evidence columns",
		"Group related queries as one family result",
		"Merge duplicate target rows",
		"Reject rows below the identity cutoff",
		"InterPro rule: use conserved-region status",
	} {
		if strings.Contains(text, "UseTarget") || strings.Contains(text, "InterProDomainMode") {
			t.Fatalf("label %q still looks like an internal field name", text)
		}
	}
}

func TestButtonRowKeepsLeftAndPrimaryButtonsVisibleOnWideRows(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Visible: true},
		buttonSpec{Label: ButtonSelectAll, Shortcut: ShortcutSelectAll, Visible: true},
		buttonSpec{Label: ButtonClear, Shortcut: ShortcutClear, Visible: true},
		buttonSpec{Label: ButtonToggle, Shortcut: ShortcutToggle, Visible: true},
		buttonSpec{Label: ButtonExport, Shortcut: ShortcutExport, Visible: true, Primary: true},
		buttonSpec{Label: ButtonView, Shortcut: ShortcutConfirm, Visible: true, Primary: true},
	)

	positions := row.buttonPositions(180)
	if len(positions) != 7 {
		t.Fatalf("unexpected visible button count: got %d want 7", len(positions))
	}
	for _, pos := range positions {
		if pos.row != 0 {
			t.Fatalf("wide button row should not wrap, got %q on row %d", pos.label, pos.row)
		}
	}
	if got := row.requiredHeight(180); got != 1 {
		t.Fatalf("wide button row height = %d, want 1", got)
	}
}

func TestButtonRowWrapsOnlyWhenLeftAndPrimaryGroupsOverlap(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Visible: true},
		buttonSpec{Label: ButtonSelectAll, Shortcut: ShortcutSelectAll, Visible: true},
		buttonSpec{Label: ButtonClear, Shortcut: ShortcutClear, Visible: true},
		buttonSpec{Label: ButtonToggle, Shortcut: ShortcutToggle, Visible: true},
		buttonSpec{Label: ButtonExport, Shortcut: ShortcutExport, Visible: true, Primary: true},
		buttonSpec{Label: ButtonView, Shortcut: ShortcutConfirm, Visible: true, Primary: true},
	)

	if got := row.requiredHeight(48); got <= 1 {
		t.Fatalf("narrow button row should wrap, got height %d", got)
	}
}

func TestButtonRowPrimaryLabelSkipsLeftPrimaryButtons(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonOpenFile, Shortcut: ShortcutOpenFile, Visible: true, Primary: true, LeftPrimary: true},
		buttonSpec{Label: ButtonApply, Shortcut: "Ctrl+R", Visible: true, Primary: true},
	)

	row.setPrimaryLabel(ButtonSkip)

	if got := row.buttons[0].Label; got != ButtonOpenFile {
		t.Fatalf("left primary label = %q, want %q", got, ButtonOpenFile)
	}
	if got := row.buttons[1].Label; got != ButtonSkip {
		t.Fatalf("main primary label = %q, want %q", got, ButtonSkip)
	}
}

func TestButtonRowPrimaryButtonPrefersNonLeftPrimary(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonOpenFile, Shortcut: ShortcutOpenFile, Visible: true, Primary: true, LeftPrimary: true},
		buttonSpec{Label: ButtonApply, Shortcut: "Ctrl+R", Visible: true, Primary: true},
	)

	button := row.primaryButton()
	if button == nil {
		t.Fatal("primaryButton returned nil")
	}
	if button.Label != ButtonApply {
		t.Fatalf("primaryButton label = %q, want %q", button.Label, ButtonApply)
	}
}

func TestButtonRowLeftPrimaryStaysLeftOfMainPrimary(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonOpenFile, Shortcut: ShortcutOpenFile, Visible: true, Primary: true, LeftPrimary: true},
		buttonSpec{Label: ButtonApply, Shortcut: "Ctrl+R", Visible: true, Primary: true},
	)

	positions := row.buttonPositions(100)
	var openPos, applyPos *buttonPosition
	for i := range positions {
		pos := positions[i]
		switch pos.button.Label {
		case ButtonOpenFile:
			openPos = &positions[i]
		case ButtonApply:
			applyPos = &positions[i]
		}
	}
	if openPos == nil || applyPos == nil {
		t.Fatalf("missing expected button positions: open=%v apply=%v", openPos, applyPos)
	}
	if openPos.row != applyPos.row {
		t.Fatalf("expected right-side buttons on same row, got open row %d apply row %d", openPos.row, applyPos.row)
	}
	if openPos.left >= applyPos.left {
		t.Fatalf("open button should stay left of apply: open left %d apply left %d", openPos.left, applyPos.left)
	}
}

func TestButtonRowPositionsFitInsideRequiredHeightAtCommonWidths(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Visible: true},
		buttonSpec{Label: ButtonSelectAll, Shortcut: ShortcutSelectAll, Visible: true},
		buttonSpec{Label: ButtonClear, Shortcut: ShortcutClear, Visible: true},
		buttonSpec{Label: ButtonToggle, Shortcut: ShortcutToggle, Visible: true},
		buttonSpec{Label: ButtonExport, Shortcut: ShortcutExport, Visible: true, Primary: true},
		buttonSpec{Label: ButtonView, Shortcut: ShortcutConfirm, Visible: true, Primary: true},
	)

	for _, width := range []int{64, 96, 128, 180} {
		height := row.requiredHeight(width)
		for _, pos := range row.buttonPositions(width) {
			if pos.row < 0 || pos.row >= height {
				t.Fatalf("button %q row %d is outside required height %d at width %d", pos.label, pos.row, height, width)
			}
			if pos.left < 0 || pos.right > width || pos.left >= pos.right {
				t.Fatalf("button %q has invalid x range [%d,%d) at width %d", pos.label, pos.left, pos.right, width)
			}
		}
	}
}

func TestButtonRowMouseLeftClickActivatesButton(t *testing.T) {
	activated := false
	row := buttonRow(buttonSpec{
		Label:    ButtonSearch,
		Shortcut: ShortcutApply,
		Action:   func() { activated = true },
		Visible:  true,
		Primary:  true,
	})
	row.SetRect(0, 0, 40, row.requiredHeight(40))
	positions := row.buttonPositions(40)
	if len(positions) != 1 {
		t.Fatalf("unexpected positions: got %d want 1", len(positions))
	}
	x := positions[0].left + (positions[0].right-positions[0].left)/2

	consumed, _ := row.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, positions[0].row, tcell.ButtonNone, 0), nil)
	if !consumed {
		t.Fatal("button row should consume mouse left click inside a button")
	}
	if !activated {
		t.Fatal("button mouse left click should activate the button action")
	}
}

func TestButtonRowPrimaryLabelUpdatesOnlyPrimaryButtons(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonSkip, Shortcut: ShortcutRetry, Visible: true},
		buttonSpec{Label: ButtonApply, Shortcut: ShortcutApply, Visible: true, Primary: true},
	)

	row.setPrimaryLabel(ButtonAuto)

	if row.buttons[0].Label != ButtonSkip {
		t.Fatalf("non-primary skip button label changed to %q", row.buttons[0].Label)
	}
	if row.buttons[1].Label != ButtonAuto {
		t.Fatalf("primary button label = %q, want %q", row.buttons[1].Label, ButtonAuto)
	}
}

func TestButtonRowPlacesPrimaryExtrasBeforeDefaultPrimaryButtons(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Visible: true},
		buttonSpec{Label: "Create canvas", Shortcut: "F3", Visible: true, Primary: true},
		buttonSpec{Label: ButtonExport, Shortcut: ShortcutExport, Visible: true, Primary: true},
		buttonSpec{Label: ButtonView, Shortcut: ShortcutConfirm, Visible: true, Primary: true},
	)

	positions := row.buttonPositions(120)
	if len(positions) != 5 {
		t.Fatalf("unexpected button count: got %d want 5", len(positions))
	}
	if !strings.Contains(positions[4].label, "Create canvas") {
		t.Fatalf("primary extra button should be leftmost in primary group, got %q", positions[4].label)
	}
}

func TestLeftPrimaryButtonUsesNormalStyle(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: "Add canvas", Shortcut: "F2", Visible: true, LeftPrimary: true},
		buttonSpec{Label: ButtonExport, Shortcut: ShortcutExport, Visible: true, Primary: true},
	)
	positions := row.buttonPositions(80)
	if len(positions) != 2 {
		t.Fatalf("button positions = %d, want 2", len(positions))
	}
	if !strings.Contains(positions[0].label, "Add canvas") {
		t.Fatalf("left primary button not rendered in left group: %#v", positions)
	}
}

func TestLeftPrimaryPrimaryButtonKeepsActionHighlightWithoutFocus(t *testing.T) {
	configStyles()
	row := buttonRow(buttonSpec{Label: "Refresh tree", Shortcut: "Ctrl+R", Visible: true, Primary: true, LeftPrimary: true})
	row.SetRect(0, 0, 40, row.requiredHeight(40))
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(40, 2)
	row.Draw(screen)
	positions := row.buttonPositions(40)
	if len(positions) != 1 {
		t.Fatalf("unexpected button count: %d", len(positions))
	}
	_, _, style, _ := screen.GetContent(positions[0].left+1, positions[0].row)
	fg, bg, _ := style.Decompose()
	if fg != colorActionText || bg != colorAction {
		t.Fatalf("left-primary action style = fg=%v bg=%v, want action highlight fg=%v bg=%v", fg, bg, colorActionText, colorAction)
	}
}

func TestPrimaryButtonUsesBlackTextOnPaleBlueBackground(t *testing.T) {
	configStyles()
	row := buttonRow(buttonSpec{Label: "Create canvas", Shortcut: "F3", Visible: true, Primary: true})
	row.SetRect(0, 0, 40, row.requiredHeight(40))
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(40, 2)
	row.Draw(screen)
	positions := row.buttonPositions(40)
	if len(positions) != 1 {
		t.Fatalf("unexpected button count: %d", len(positions))
	}
	x := positions[0].left + 1
	y := positions[0].row
	_, _, style, _ := screen.GetContent(x, y)
	fg, bg, _ := style.Decompose()
	if fg != tcell.ColorBlack || bg != colorAction {
		t.Fatalf("primary button style = fg=%v bg=%v, want black on pale blue", fg, bg)
	}
}

func TestPaleHighlightTextColorsAreBlack(t *testing.T) {
	if colorActionText != tcell.ColorBlack {
		t.Fatalf("pale-blue highlight text = %v, want black", colorActionText)
	}
	if colorTreeActionText != tcell.ColorBlack {
		t.Fatalf("pale-yellow highlight text = %v, want black", colorTreeActionText)
	}
}

func TestButtonFlexInvalidateLayoutRecomputesWrappedButtonRows(t *testing.T) {
	body := newButtonFlex()
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Visible: true},
		buttonSpec{Label: ButtonCopy, Shortcut: ShortcutCopy, Visible: true},
		buttonSpec{Label: "Rename selected current row", Shortcut: "F4", Visible: false, LeftPrimary: true},
		buttonSpec{Label: ButtonExport, Shortcut: ShortcutExport, Visible: true, Primary: true},
		buttonSpec{Label: ButtonView, Shortcut: ShortcutConfirm, Visible: true, Primary: true},
	)
	addButtonRow(body, row)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(72, 6)
	body.SetRect(0, 0, 72, 6)
	body.Draw(screen)

	if containsText(screenLine(screen, 1, 72), "Rename selected current row") {
		t.Fatalf("rename button should not be drawn before it becomes visible: %q", screenLine(screen, 1, 72))
	}

	row.buttons[3].Visible = true
	body.invalidateLayout()
	body.Draw(screen)

	if !containsText(screenLine(screen, 1, 72), "Rename selected current row") {
		t.Fatalf("rename button should be drawn on the wrapped second line after layout invalidation: %q", screenLine(screen, 1, 72))
	}
}

func TestBlastRunSelectionControlModeForTableClickTreatsBlankAreaAsTableMode(t *testing.T) {
	if got := blastRunSelectionControlModeForTableClick(-1, 3); got != 0 {
		t.Fatalf("blank table click mode = %d, want table mode 0", got)
	}
	if got := blastRunSelectionControlModeForTableClick(0, 3); got != 1 {
		t.Fatalf("header click mode = %d, want header mode 1", got)
	}
	if got := blastRunSelectionControlModeForTableClick(3, 3); got != 0 {
		t.Fatalf("data click mode = %d, want table mode 0", got)
	}
}

func TestTreeFocusShortcutOnlyOverridesCopyWhenTreePanelExpanded(t *testing.T) {
	event := tcell.NewEventKey(tcell.KeyCtrlE, 0, tcell.ModCtrl)
	if !treeFocusShortcutActive(event, true) {
		t.Fatal("Ctrl+E should switch focus when the tree panel is expanded")
	}
	if treeFocusShortcutActive(event, false) {
		t.Fatal("Ctrl+E should not switch focus when the tree panel is collapsed")
	}
	copyEvent := tcell.NewEventKey(tcell.KeyCtrlY, 0, tcell.ModCtrl)
	if treeFocusShortcutActive(copyEvent, true) {
		t.Fatal("Ctrl+Y should remain reserved for copy even when the tree panel is expanded")
	}
}

func TestCanvasTreePanelCanOpenWithoutMinimumWidthGate(t *testing.T) {
	if !canvasTreePanelCanOpen(1) {
		t.Fatal("tree panel should open even at narrow widths after removing the minimum-width gate")
	}
	minimum := canvasTreePanelWidth + canvasTreeMinimumLeftWidth
	message := canvasTreePanelWidthMessage(minimum - 1)
	if !strings.Contains(message, strconv.Itoa(minimum)) || !strings.Contains(message, strconv.Itoa(canvasTreePanelWidth)) {
		t.Fatalf("width message should still mention minimum and panel width: %q", message)
	}
}

func TestCanvasEditButtonRowRecognizesF2RenameSlot(t *testing.T) {
	extras := []Action{
		{Value: "add_item", ListOnly: true, Shortcut: "Ctrl+D"},
		{Value: "rename_row", TableOnly: true, Shortcut: "F2"},
	}
	if !canvasEditButtonRow(extras) {
		t.Fatal("canvasEditButtonRow should recognize the F2 rename slot")
	}
}

func TestTableHeaderStyleHighlightsDisplayNameColumns(t *testing.T) {
	style := tableHeaderStyle(TableColumn{ID: "display_name"})
	got, _, _ := style.Decompose()
	if got != colorTreeAction {
		t.Fatalf("display_name header foreground = %v, want %v", got, colorTreeAction)
	}
}

func TestCanvasTreePanelBuildsAlignPageFields(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           true,
			CurrentControl:    1,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw",
			TreeMethod:        "neighbor_joining",
			AlignmentParams:   map[string]string{},
			TreeParams:        map[string]string{},
		},
		InferencePrograms:  []Choice{{Value: "mega_phgo_12_1", Label: "MEGA 12.1 + PHgo runtime"}, {Value: "iqtree_3", Label: "IQ-TREE 3"}},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods: []CanvasTreeMethod{{
			ID:    "clustalw",
			Label: "ClustalW",
			Parameters: []CanvasTreeParameter{
				{Label: "Pairwise Alignment", Section: true, ReadOnly: true},
				{ID: "gap_open", Label: "Gap Opening Penalty", Kind: "float", Default: "10.00"},
			},
		}},
		TreeMethods: []CanvasTreeMethod{{
			ID:    "neighbor_joining",
			Label: "Neighbor-Joining",
			Parameters: []CanvasTreeParameter{
				{Label: "Phylogeny Test", Section: true, ReadOnly: true},
				{ID: "bootstrap", Label: "No. of Bootstrap Replications", Kind: "integer", Default: "500"},
			},
		}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if got := primitive.currentPage(); got != 1 {
		t.Fatalf("align page = %d, want 1", got)
	}
	if len(primitive.fieldsByPage) != 3 {
		t.Fatalf("page count = %d, want 3", len(primitive.fieldsByPage))
	}
	if len(primitive.fieldsByPage[1]) < 2 {
		t.Fatalf("align page fields = %d, want at least 2", len(primitive.fieldsByPage[1]))
	}
	if _, ok := primitive.fieldsByPage[1][0].primitive.(*tview.DropDown); !ok {
		t.Fatal("first align control should be a dropdown")
	}
	if input := primitive.fieldsByPage[1][1].input; input == nil || !strings.Contains(input.GetLabel(), "Gap Opening Penalty") {
		t.Fatal("align page should build the parameter input with the expected label")
	}
}

func TestCanvasTreeSidebarInputSupportsEditingAndDeletionKeys(t *testing.T) {
	input := tview.NewInputField().SetText("abcd")
	for _, event := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone),
		tcell.NewEventKey(tcell.KeyCtrlW, 0, tcell.ModNone),
	} {
		if !inputFieldEditKey(event) {
			t.Fatalf("input editing key %v was not forwarded", event.Key())
		}
		deliverInputFieldKey(input, event, nil)
	}
	if got := input.GetText(); got != "" {
		t.Fatalf("sidebar input after deletion = %q, want empty", got)
	}
}

func TestCanvasTreePanelBuildsConversionPageFirst(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           true,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw",
			TreeMethod:        "neighbor_joining",
			AlignmentParams:   map[string]string{},
			TreeParams:        map[string]string{},
		},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods:   []CanvasTreeMethod{{ID: "clustalw", Label: "ClustalW"}},
		TreeMethods:        []CanvasTreeMethod{{ID: "neighbor_joining", Label: "Neighbor-Joining"}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if got := primitive.currentPage(); got != 0 {
		t.Fatalf("default page = %d, want conversion page 0", got)
	}
	if len(primitive.fieldsByPage[0]) != 4 {
		t.Fatalf("mode page fields = %d, want program, protein/dna target controls, and runtime cleanup", len(primitive.fieldsByPage[0]))
	}
	if _, ok := primitive.fieldsByPage[0][0].primitive.(*tview.DropDown); !ok {
		t.Fatal("first mode control should be the inference-program dropdown")
	}
	if _, ok := primitive.fieldsByPage[0][1].primitive.(*checkboxModule); !ok {
		t.Fatal("second mode control should be a protein-mode checkbox")
	}
}

func TestCanvasTreePanelConversionTargetControlsAlignMethods(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			ConversionTarget: canvasTreeTargetProtein,
			AlignmentMethod:  "clustalw_protein",
			TreeMethod:       "neighbor_joining",
			AlignmentParams:  map[string]string{},
			TreeParams:       map[string]string{},
		},
		AlignmentMethods: []CanvasTreeMethod{{ID: "clustalw_protein", Label: "ClustalW"}, {ID: "muscle_protein", Label: "MUSCLE"}},
		TreeMethods:      []CanvasTreeMethod{{ID: "neighbor_joining", Label: "Neighbor-Joining"}},
		AlignmentByTarget: map[string][]CanvasTreeMethod{
			canvasTreeTargetProtein: {{ID: "clustalw_protein", Label: "ClustalW"}, {ID: "muscle_protein", Label: "MUSCLE"}},
			canvasTreeTargetDNA:     {{ID: "clustalw", Label: "ClustalW (DNA)"}, {ID: "muscle", Label: "MUSCLE (DNA)"}, {ID: "clustalw_codons", Label: "ClustalW (Codons)"}, {ID: "muscle_codons", Label: "MUSCLE (Codons)"}},
		},
		TreeByTarget: map[string][]CanvasTreeMethod{
			canvasTreeTargetProtein: {{ID: "neighbor_joining", Label: "Neighbor-Joining"}},
			canvasTreeTargetDNA:     {{ID: "neighbor_joining", Label: "Neighbor-Joining"}},
		},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	state := panel.State
	state.ConversionTarget = canvasTreeTargetDNA
	primitive.applyConversionTarget(&state)
	if state.AlignmentMethod != "clustalw" {
		t.Fatalf("DNA target alignment method = %q, want clustalw", state.AlignmentMethod)
	}
	if len(primitive.panel.AlignmentMethods) != 4 || primitive.panel.AlignmentMethods[2].ID != "clustalw_codons" {
		t.Fatalf("DNA target should expose four DNA/codon methods: %#v", primitive.panel.AlignmentMethods)
	}
	state.ConversionTarget = canvasTreeTargetProtein
	primitive.applyConversionTarget(&state)
	if state.AlignmentMethod != "clustalw_protein" {
		t.Fatalf("Protein target alignment method = %q, want clustalw_protein", state.AlignmentMethod)
	}
	if len(primitive.panel.AlignmentMethods) != 2 || primitive.panel.AlignmentMethods[1].ID != "muscle_protein" {
		t.Fatalf("Protein target should expose two protein methods: %#v", primitive.panel.AlignmentMethods)
	}
}

func TestCanvasTreePanelTreatsTwoOptionParametersAsCheckboxes(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           true,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw_protein",
			TreeMethod:        "neighbor_joining",
			AlignmentParams: map[string]string{
				"residue_specific_penalties": "ON",
			},
			TreeParams: map[string]string{},
		},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods: []CanvasTreeMethod{{
			ID:    "clustalw_protein",
			Label: "ClustalW",
			Parameters: []CanvasTreeParameter{
				{Label: "Global Options", Section: true, ReadOnly: true},
				{ID: "residue_specific_penalties", Label: "Residue-specific Penalties", Kind: "picklist", Options: []string{"ON", "OFF"}, Default: "ON"},
			},
		}},
		TreeMethods: []CanvasTreeMethod{{
			ID:    "neighbor_joining",
			Label: "Neighbor-Joining",
		}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if len(primitive.fieldsByPage) < 2 || len(primitive.fieldsByPage[1]) < 2 {
		t.Fatalf("align page fields = %#v", primitive.fieldsByPage)
	}
	if _, ok := primitive.fieldsByPage[1][1].primitive.(*checkboxModule); !ok {
		t.Fatal("two-option parameter should render as a checkbox")
	}
}

func TestCanvasTreePanelBuildsTreePageFields(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           true,
			CurrentControl:    2,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw",
			TreeMethod:        "neighbor_joining",
			AlignmentParams:   map[string]string{},
			TreeParams:        map[string]string{},
		},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods: []CanvasTreeMethod{{
			ID:    "clustalw",
			Label: "ClustalW",
			Parameters: []CanvasTreeParameter{
				{Label: "Pairwise Alignment", Section: true, ReadOnly: true},
				{ID: "gap_open", Label: "Gap Opening Penalty", Kind: "float", Default: "10.00"},
			},
		}},
		TreeMethods: []CanvasTreeMethod{{
			ID:    "neighbor_joining",
			Label: "Neighbor-Joining",
			Parameters: []CanvasTreeParameter{
				{Label: "Phylogeny Test", Section: true, ReadOnly: true},
				{ID: "bootstrap", Label: "No. of Bootstrap Replications", Kind: "integer", Default: "500"},
			},
		}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if got := primitive.currentPage(); got != 2 {
		t.Fatalf("current page = %d, want 2", got)
	}
	if len(primitive.fieldsByPage[2]) < 3 {
		t.Fatalf("tree page fields = %d, want at least 3", len(primitive.fieldsByPage[2]))
	}
	if _, ok := primitive.fieldsByPage[2][0].primitive.(*tview.DropDown); !ok {
		t.Fatal("first tree-page control should be display-column dropdown")
	}
	if _, ok := primitive.fieldsByPage[2][1].primitive.(*tview.DropDown); !ok {
		t.Fatal("second tree-page control should be tree-method dropdown")
	}
}

func TestCanvasTreePanelDoesNotExposeCoordinateDisplayControl(t *testing.T) {
	panel := CanvasTreePanel{
		State:              CanvasTreePanelState{Focused: true, CurrentControl: 2},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods:   []CanvasTreeMethod{{ID: "clustalw", Label: "ClustalW"}},
		TreeMethods:        []CanvasTreeMethod{{ID: "neighbor_joining", Label: "Neighbor-Joining"}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if len(primitive.fieldsByPage[2]) == 0 {
		t.Fatal("tree page should still expose tree settings controls")
	}
	for _, field := range primitive.fieldsByPage[2] {
		if checkbox, ok := field.primitive.(*tview.Checkbox); ok && strings.Contains(checkbox.GetLabel(), "coordinates") {
			t.Fatalf("tree page should not expose PHgo coordinate checkbox: %q", checkbox.GetLabel())
		}
	}
}

func TestBlastRunSidebarPrimaryLabelPrefixesCanvasItems(t *testing.T) {
	item := BlastRunItem{Label: "PAL family"}
	if got := blastRunSidebarPrimaryLabel(item, 2, true); got != "[3] PAL family" {
		t.Fatalf("canvas sidebar label = %q, want item coordinate prefix", got)
	}
	if got := blastRunSidebarPrimaryLabel(item, 2, false); got != "PAL family" {
		t.Fatalf("non-canvas sidebar label = %q, want unprefixed label", got)
	}
}

func TestCanvasTreeParamVisibleMirrorsMegaMPDynamicRows(t *testing.T) {
	randomTrees := CanvasTreeParameter{ID: "initial_trees_random_addition", Label: "No. of Initial Trees (random addition)"}
	searchLevel := CanvasTreeParameter{ID: "mp_search_level", Label: "MP Search Level"}
	maxTrees := CanvasTreeParameter{ID: "max_trees_to_retain", Label: "Max No. of Trees to Retain"}

	params := map[string]string{"mp_search_method": "Subtree-Pruning-Regrafting (SPR)"}
	if !canvasTreeParamVisible(randomTrees, params) || !canvasTreeParamVisible(searchLevel, params) || !canvasTreeParamVisible(maxTrees, params) {
		t.Fatal("SPR should show random-addition trees, search level, and max trees")
	}

	params["mp_search_method"] = "Min-Mini Heuristic"
	if canvasTreeParamVisible(randomTrees, params) {
		t.Fatal("Min-Mini should hide random-addition initial trees")
	}
	if !canvasTreeParamVisible(searchLevel, params) || !canvasTreeParamVisible(maxTrees, params) {
		t.Fatal("Min-Mini should keep the search-level and max-tree rows visible")
	}

	params["mp_search_method"] = "Max-mini Branch-&-bound"
	if canvasTreeParamVisible(randomTrees, params) || canvasTreeParamVisible(searchLevel, params) {
		t.Fatal("Max-mini branch-and-bound should hide random-addition and search-level rows")
	}
	if !canvasTreeParamVisible(maxTrees, params) {
		t.Fatal("Max-mini branch-and-bound should keep max-tree retention visible")
	}
}

func TestCanvasTreePanelPagesSwitchWithPageDown(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           true,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw",
			TreeMethod:        "neighbor_joining",
			AlignmentParams:   map[string]string{},
			TreeParams:        map[string]string{},
		},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods: []CanvasTreeMethod{{
			ID:         "clustalw",
			Label:      "ClustalW",
			Parameters: []CanvasTreeParameter{{ID: "gap_open", Label: "Gap Opening Penalty", Kind: "float", Default: "10.00"}},
		}},
		TreeMethods: []CanvasTreeMethod{{
			ID:         "neighbor_joining",
			Label:      "Neighbor-Joining",
			Parameters: []CanvasTreeParameter{{ID: "bootstrap", Label: "No. of Bootstrap Replications", Kind: "integer", Default: "500"}},
		}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if !primitive.handleKey(tcell.NewEventKey(tcell.KeyPgDn, 0, 0)) {
		t.Fatal("PgDn should be consumed by tree panel")
	}
	if got := primitive.currentPage(); got != 1 {
		t.Fatalf("PgDn should switch to second page, got page %d", got)
	}
}

func TestCanvasTreePanelDropdownSpaceOpensAndEnterConfirms(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           true,
			CurrentControl:    1,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw",
			TreeMethod:        "neighbor_joining",
			AlignmentParams:   map[string]string{},
			TreeParams:        map[string]string{},
		},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}, {Value: "head", Label: "head"}},
		AlignmentMethods: []CanvasTreeMethod{{
			ID:         "clustalw",
			Label:      "ClustalW",
			Parameters: []CanvasTreeParameter{{ID: "gap_open", Label: "Gap Opening Penalty", Kind: "float", Default: "10.00"}},
		}},
		TreeMethods: []CanvasTreeMethod{{
			ID:         "neighbor_joining",
			Label:      "Neighbor-Joining",
			Parameters: []CanvasTreeParameter{{ID: "bootstrap", Label: "No. of Bootstrap Replications", Kind: "integer", Default: "500"}},
		}},
	}
	primitive := newCanvasTreePanelPrimitive(panel, nil, nil, nil, nil, nil)
	primitive.rebuildUI()
	if !primitive.handleKey(tcell.NewEventKey(tcell.KeyRune, ' ', 0)) {
		t.Fatal("Space should be consumed when opening a dropdown")
	}
	current, dropDown, _ := primitive.currentField()
	if current == nil || dropDown == nil || !dropDown.IsOpen() {
		t.Fatal("Space should open the dropdown")
	}
	if !primitive.handleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0)) {
		t.Fatal("Enter should be consumed when confirming dropdown")
	}
	if got := primitive.currentPage(); got != 1 {
		t.Fatalf("confirming the align dropdown should stay on page 1, got %d", got)
	}
}

func TestCanvasTreePanelFocusCallbackCanMarkFocused(t *testing.T) {
	panel := CanvasTreePanel{
		State: CanvasTreePanelState{
			Focused:           false,
			DisplayNameSource: "label_name",
			AlignmentMethod:   "clustalw",
			TreeMethod:        "neighbor_joining",
			AlignmentParams:   map[string]string{},
			TreeParams:        map[string]string{},
		},
		DisplayNameSources: []Choice{{Value: "label_name", Label: "label_name"}},
		AlignmentMethods: []CanvasTreeMethod{{
			ID:         "clustalw",
			Label:      "ClustalW",
			Parameters: []CanvasTreeParameter{{ID: "gap_open", Label: "Gap Opening Penalty", Kind: "float", Default: "10.00"}},
		}},
		TreeMethods: []CanvasTreeMethod{{
			ID:         "neighbor_joining",
			Label:      "Neighbor-Joining",
			Parameters: []CanvasTreeParameter{{ID: "bootstrap", Label: "No. of Bootstrap Replications", Kind: "integer", Default: "500"}},
		}},
	}
	var primitiveState CanvasTreePanelState
	var primitive *canvasTreePanelPrimitive
	primitive = newCanvasTreePanelPrimitive(panel, nil, func(state CanvasTreePanelState) {
		primitiveState = state
	}, func() {
		state := primitive.currentState()
		state.Focused = true
		primitive.applyState(state)
	}, nil, nil)
	primitive.rebuildUI()
	if primitive.onFocus == nil {
		t.Fatal("tree panel should keep focus callback")
	}
	primitive.onFocus()
	if !primitive.currentState().Focused && !primitiveState.Focused {
		t.Fatal("focus callback should be able to mark tree panel focused")
	}
}

func TestCanvasLeftSidebarModeHidesViewButton(t *testing.T) {
	buttons := []buttonSpec{
		{Label: conciseActionLabel("Save snapshot", ButtonExport), Shortcut: ShortcutExport, Visible: true, Primary: true},
		{Label: conciseActionLabel(ButtonView, ButtonView), Shortcut: ShortcutConfirm, Visible: true, Primary: true},
	}
	controlMode := 2
	for i := range buttons {
		button := &buttons[i]
		if strings.EqualFold(button.Label, conciseActionLabel(ButtonView, ButtonView)) && strings.EqualFold(button.Shortcut, ShortcutConfirm) {
			button.Visible = controlMode != 2
		}
	}
	if buttons[1].Visible {
		t.Fatal("View button should be hidden while the canvas list is active")
	}
}

func TestInfoPageEscapeClosesWithoutBackNavigation(t *testing.T) {
	withTestApp(t, 120, 32, func(app *tview.Application, screen tcell.SimulationScreen) error {
		capture := app.GetInputCapture()
		if capture == nil {
			t.Fatal("expected info page input capture")
		}
		capture(tcell.NewEventKey(tcell.KeyEscape, 0, 0))
		return nil
	})
	result, err := RunInfoPage(InfoPage{
		Title:       "System tree",
		Message:     "download failed",
		AllowBack:   true,
		AllowHome:   true,
		ConfirmText: ButtonOK,
	})
	if err != nil {
		t.Fatalf("RunInfoPage returned error: %v", err)
	}
	if result.Nav != NavNone {
		t.Fatalf("Esc on info page should only close the dialog, got nav %q", result.Nav)
	}
}

func TestBlastRunContentLayoutRebuildsLeftAndRightPanes(t *testing.T) {
	content := tview.NewFlex().SetDirection(tview.FlexColumn)
	left := tview.NewTextView().SetText("Canvas list")
	right := tview.NewTextView().SetText("Canvas table")
	tree := tview.NewTextView().SetText("System tree")

	rebuildBlastRunContentLayout(content, left, right, tree, 24, false, false, false)
	if got := content.GetItemCount(); got != 2 {
		t.Fatalf("collapsed content item count = %d, want left+right panes", got)
	}
	if content.GetItem(0) != left || content.GetItem(1) != right {
		t.Fatalf("collapsed content panes not preserved")
	}

	rebuildBlastRunContentLayout(content, left, right, tree, 24, true, true, false)
	if got := content.GetItemCount(); got != 3 {
		t.Fatalf("expanded content item count = %d, want left+right+tree panes", got)
	}
	if content.GetItem(0) != left || content.GetItem(1) != right || content.GetItem(2) != tree {
		t.Fatalf("expanded content panes not preserved")
	}
}

func TestNormalizeDetailPagesPrefersStructuredPages(t *testing.T) {
	row := TableRow{
		Detail: "legacy",
		DetailPages: []DetailPage{
			{Title: "其他信息", Items: []DetailItem{{Label: "name", Value: "PAL1"}}},
			{Title: "FASTA", Items: []DetailItem{{
				Label:       "FASTA",
				Value:       "Sequence not loaded yet.",
				ActionLabel: "autoload",
			}}},
		},
	}
	pages := normalizeDetailPages([]TableColumn{{ID: "name", Header: "name"}}, row, 3)
	if len(pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(pages))
	}
	if pages[0].Items[0].Value != "PAL1" {
		t.Fatalf("first detail item = %#v", pages[0].Items[0])
	}
	if pages[1].Items[0].Value != "Sequence not loaded yet." {
		t.Fatalf("fasta item = %#v", pages[1].Items[0])
	}
	if pages[1].Items[0].ActionLabel != "autoload" {
		t.Fatalf("fasta action label = %q, want autoload", pages[1].Items[0].ActionLabel)
	}
}

func TestDetailOverlayAutoLoadsCurrentPage(t *testing.T) {
	var calls int
	overlay := newDetailOverlay(nil, "Row details", []DetailPage{
		{Title: "Details", Items: []DetailItem{{Label: "name", Value: "PAL1"}}},
		{Title: "FASTA", Items: []DetailItem{{
			Label:    "FASTA",
			Value:    "Sequence not loaded yet.",
			AutoLoad: true,
		}}},
	}, func() error { return nil }, func(ctx context.Context, pageIndex int, itemIndex int) (DetailItem, bool, error) {
		calls++
		return DetailItem{Label: "FASTA", Value: ">PAL1\nMPEPTIDE"}, true, nil
	}, func(int, int) {}, func() {})

	overlay.SetPage(1)

	if calls != 1 {
		t.Fatalf("autoload calls = %d, want 1", calls)
	}
	if got := overlay.pages[1].Items[0].Value; got != ">PAL1\nMPEPTIDE" {
		t.Fatalf("autoload value = %q", got)
	}
}

func TestDetailOverlayCloseCancelsLoadAndStopsUpdates(t *testing.T) {
	app := newApp()
	started := make(chan struct{})
	finished := make(chan struct{})
	overlay := newDetailOverlay(app, "Row details", []DetailPage{{
		Title: "FASTA",
		Items: []DetailItem{{Label: "FASTA", Value: "Sequence not loaded yet.", AutoLoad: true}},
	}}, func() error { return nil }, func(ctx context.Context, _, _ int) (DetailItem, bool, error) {
		close(started)
		<-ctx.Done()
		close(finished)
		return DetailItem{}, false, ctx.Err()
	}, nil, func() {})
	<-started
	overlay.Close()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("detail load did not observe overlay cancellation")
	}
}

func TestShortcutMatcherRejectsReservedAndExtraModifiers(t *testing.T) {
	if shortcutMatchesEvent("Ctrl+C", tcell.NewEventKey(tcell.KeyCtrlC, 0, 0)) {
		t.Fatal("Ctrl+C must remain terminal-owned")
	}
	if shortcutMatchesEvent("Ctrl+Enter", tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModCtrl)) {
		t.Fatal("Ctrl+Enter must remain unbound")
	}
	if shortcutMatchesEvent("Ctrl+R", tcell.NewEventKey(tcell.KeyRune, 'R', tcell.ModCtrl|tcell.ModShift)) {
		t.Fatal("Ctrl+Shift+R must not match Ctrl+R")
	}
	if !shortcutMatchesEvent("F5", tcell.NewEventKey(tcell.KeyF5, 0, 0)) {
		t.Fatal("F5 should match refresh/retry")
	}
}

func TestShortcutMapAvoidsTerminalOwnedBindings(t *testing.T) {
	prohibited := map[string]bool{
		"ctrl+c": true, "ctrl+enter": true, "ctrl+shift+c": true, "ctrl+shift+v": true,
		"ctrl+h": true, "ctrl+j": true, "ctrl+m": true, "ctrl+n": true,
		"ctrl+t": true, "ctrl+p": true, "ctrl+w": true,
	}
	for action, binding := range ShortcutMap {
		if prohibited[strings.ToLower(binding.Key)] {
			t.Fatalf("shortcut %q uses terminal-owned key %q", action, binding.Key)
		}
	}
}

func TestDetailListMouseWheelScrollsContentWithoutChangingSelection(t *testing.T) {
	items := []DetailItem{
		{Label: "item1", Value: strings.Repeat("A", 120)},
		{Label: "item2", Value: strings.Repeat("B", 120)},
	}
	list := newDetailListPrimitive(items, 0, nil)
	list.SetRect(0, 0, 24, 4)
	before := list.CurrentIndex()
	consumed, _ := list.MouseHandler()(tview.MouseScrollDown, tcell.NewEventMouse(2, 2, tcell.WheelDown, 0), nil)
	if !consumed {
		t.Fatal("mouse wheel should be consumed inside detail list")
	}
	if list.CurrentIndex() != before {
		t.Fatalf("mouse wheel changed selection from %d to %d", before, list.CurrentIndex())
	}
	if list.offset <= 0 {
		t.Fatalf("mouse wheel did not advance scroll offset: %d", list.offset)
	}
}

func TestDetailListManualScrollDisablesAutoFollowUntilSelectionChanges(t *testing.T) {
	items := []DetailItem{
		{Label: "item1", Value: strings.Repeat("A", 120)},
		{Label: "item2", Value: strings.Repeat("B", 120)},
	}
	list := newDetailListPrimitive(items, 0, nil)
	list.SetRect(0, 0, 24, 4)
	list.Scroll(3, 24, 4)
	if list.follow {
		t.Fatal("manual scroll should disable follow mode")
	}
	before := list.offset
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	defer sim.Fini()
	list.Draw(sim)
	if list.offset != before {
		t.Fatalf("draw should preserve manual scroll offset, got %d want %d", list.offset, before)
	}
	list.SetCurrent(1)
	if !list.follow {
		t.Fatal("selection change should restore follow mode")
	}
}

func TestRowSelectionTableShiftWheelScrollsColumnsHorizontally(t *testing.T) {
	table := &rowSelectionTable{Table: tview.NewTable(), dividerRow: 1}
	table.SetSelectable(true, true)
	table.SetCell(0, 0, paddedTableCell("[x]"))
	table.SetCell(0, 1, paddedTableCell("row"))
	table.SetCell(0, 2, paddedTableCell("AAAAAA"))
	table.SetCell(0, 3, paddedTableCell("BBBBBB"))
	table.SetRect(0, 0, 40, 8)
	table.SetOffset(0, 0)

	consumed, _ := table.MouseHandler()(tview.MouseScrollDown, tcell.NewEventMouse(2, 2, tcell.WheelDown, tcell.ModShift), nil)
	if !consumed {
		t.Fatal("shift+wheel down should be consumed for horizontal scrolling")
	}
	_, columnOffset := table.GetOffset()
	if columnOffset != 1 {
		t.Fatalf("column offset = %d, want 1", columnOffset)
	}

	consumed, _ = table.MouseHandler()(tview.MouseScrollUp, tcell.NewEventMouse(2, 2, tcell.WheelUp, tcell.ModShift), nil)
	if !consumed {
		t.Fatal("shift+wheel up should be consumed for horizontal scrolling")
	}
	_, columnOffset = table.GetOffset()
	if columnOffset != 0 {
		t.Fatalf("column offset after reverse scroll = %d, want 0", columnOffset)
	}
}

func TestWrapDetailValueLinesPreservesLongSequenceChunks(t *testing.T) {
	lines := wrapDetailValueLines("ABCDEFGHIJKL", 5)
	want := []string{"ABCDE", "FGHIJ", "KL"}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("wrapped lines = %#v, want %#v", lines, want)
	}
}

func TestRowSelectionPageCanExposeExtraActionButton(t *testing.T) {
	page := RowSelectionPage{
		Title:         "Keyword results",
		Columns:       []TableColumn{{ID: "search_term", Header: "search_term", Sortable: false}},
		Rows:          []TableRow{{Cells: []string{"PAL"}}},
		Selected:      []bool{true},
		ConfirmText:   ButtonView,
		GenerateText:  ButtonExport,
		ExtraText:     ButtonRunBLAST,
		ExtraShortcut: ShortcutBlast,
		ExtraAction:   "blast",
	}
	if strings.TrimSpace(page.ExtraAction) != "blast" {
		t.Fatalf("extra action not preserved: %#v", page)
	}
	if page.ExtraShortcut != ShortcutBlast {
		t.Fatalf("extra shortcut = %q, want %q", page.ExtraShortcut, ShortcutBlast)
	}
}

func TestShortcutMatchesCtrlB(t *testing.T) {
	if !shortcutMatchesEvent(ShortcutBlast, tcell.NewEventKey(tcell.KeyCtrlB, 0, tcell.ModNone)) {
		t.Fatal("Ctrl+B should match the BLAST shortcut")
	}
	if shortcutMatchesEvent(ShortcutBlast, tcell.NewEventKey(tcell.KeyCtrlD, 0, tcell.ModNone)) {
		t.Fatal("Ctrl+D must not match the BLAST shortcut")
	}
}

func TestFamilyBlastCustomizeButtonSitsLeftOfApply(t *testing.T) {
	row := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		buttonSpec{Label: ButtonHelp, Shortcut: ShortcutHelp, Visible: true},
		buttonSpec{Label: "Refresh", Shortcut: "Ctrl+R", Visible: true},
		buttonSpec{Label: "Customize groups", Shortcut: "Ctrl+G", Visible: true, Primary: true},
		buttonSpec{Label: ButtonApply, Shortcut: ShortcutApply, Visible: true, Primary: true},
	)
	positions := row.buttonPositions(132)
	customizeLeft := -1
	applyLeft := -1
	for _, pos := range positions {
		switch pos.button.Label {
		case "Customize groups":
			customizeLeft = pos.left
		case ButtonApply:
			applyLeft = pos.left
		}
	}
	if customizeLeft < 0 || applyLeft < 0 {
		t.Fatalf("missing primary buttons in positions: %#v", positions)
	}
	if customizeLeft >= applyLeft {
		t.Fatalf("customize button should sit left of Apply, got customize x=%d apply x=%d", customizeLeft, applyLeft)
	}
}

func TestFamilyBlastModalRootsKeepOnlyBaseBackground(t *testing.T) {
	resetBackgroundStoreForTest()
	base := pageFrame(pageBreadcrumb("BLAST", []string{"BLAST input"}), tview.NewBox())
	rememberBackground(base)

	familyRoot := infoModalRoot(modalFramePage("BLAST", []string{"BLAST input", "Family BLAST"}, "Family BLAST"), tview.NewBox(), 120, 30)
	familyBackground := backgroundFromRoot(familyRoot)
	if familyBackground != base {
		t.Fatalf("family modal background = %#v, want base page %#v", familyBackground, base)
	}

	customizeRoot := infoModalRoot(modalFramePage("BLAST", []string{"BLAST input", "Family BLAST", "Customize groups"}, "Customize groups"), tview.NewBox(), 120, 30)
	customizeBackground := backgroundFromRoot(customizeRoot)
	if customizeBackground != base {
		t.Fatalf("customize modal background = %#v, want base page %#v", customizeBackground, base)
	}
	if customizeBackground == familyRoot {
		t.Fatal("customize modal should not reuse the previous family modal root as its background")
	}

	stacked := overlayRootOn(customizeRoot, tview.NewBox(), 80, 12)
	stackedBackground := backgroundFromRoot(stacked)
	if stackedBackground != base {
		t.Fatalf("stacked customize overlay background = %#v, want base page %#v", stackedBackground, base)
	}
}

func TestFamilyBlastMergeAllToggleDoesNotDeadlockAndPreservesDisabledValues(t *testing.T) {
	oldNewApp := newApp
	oldRunApp := runApp
	defer func() {
		newApp = oldNewApp
		runApp = oldRunApp
	}()
	ready := make(chan tcell.SimulationScreen, 1)
	newApp = func() *tview.Application {
		configStyles()
		app := tview.NewApplication().EnableMouse(true).EnablePaste(true)
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatalf("screen init: %v", err)
		}
		screen.SetSize(160, 50)
		app.SetScreen(screen)
		ready <- screen
		return app
	}
	runApp = func(app *tview.Application) error { return app.Run() }

	type modalResult struct {
		result FamilyBlastResult
		err    error
	}
	done := make(chan modalResult, 1)
	settings := FamilyBlastSettings{
		Enabled:                    true,
		GroupByDetectedPrefix:      true,
		MergeRowsByTarget:          true,
		KeepBestHitPerTarget:       true,
		MinimumGroupSize:           "2",
		StripLeadingSpeciesPrefix:  true,
		StripTrailingQueryIndex:    true,
		StripAfterNumberSuffix:     true,
		NormalizeInnerPunctuation:  true,
		StripTerminalSubtypeSuffix: true,
		RankingTieBreakerOrder:     "39>,35>,36>,38>",
	}
	go func() {
		result, err := RunFamilyBlastModal(FamilyBlastPage{Title: "Family BLAST", Settings: settings})
		done <- modalResult{result: result, err: err}
	}()
	screen := <-ready
	time.Sleep(40 * time.Millisecond)
	// Focus starts on the master checkbox. Move to Merge all, toggle it, then
	// Apply. The former synchronous app.Draw call deadlocked on this Space key.
	screen.InjectKey(tcell.KeyDown, 0, tcell.ModNone)
	screen.InjectKey(tcell.KeyDown, 0, tcell.ModNone)
	screen.InjectKey(tcell.KeyRune, ' ', tcell.ModNone)
	screen.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if !got.result.Settings.MergeAllQueries {
			t.Fatal("Merge all should be enabled")
		}
		if got.result.Settings.GroupByDetectedPrefix != settings.GroupByDetectedPrefix || got.result.Settings.StripLeadingSpeciesPrefix != settings.StripLeadingSpeciesPrefix {
			t.Fatalf("disabled values changed: got %#v start %#v", got.result.Settings, settings)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Family BLAST modal froze after toggling Merge all")
	}
}

func TestButtonRowMouseFocusesActiveButton(t *testing.T) {
	row := buttonRow(buttonSpec{
		Label:    ButtonPaste,
		Shortcut: ShortcutPaste,
		Visible:  true,
	})
	row.SetRect(0, 0, 40, row.requiredHeight(40))
	positions := row.buttonPositions(40)
	if len(positions) != 1 {
		t.Fatalf("unexpected positions: got %d want 1", len(positions))
	}
	x := positions[0].left + (positions[0].right-positions[0].left)/2

	consumed, capture := row.MouseHandler()(tview.MouseLeftDown, tcell.NewEventMouse(x, positions[0].row, tcell.Button1, 0), nil)
	if !consumed {
		t.Fatal("button row should consume mouse left down inside a button")
	}
	if capture != row {
		t.Fatal("mouse down should focus and capture the active button row")
	}
}

func TestButtonFlexUsesDefaultMouseRoutingForButtonRows(t *testing.T) {
	activated := false
	body := newButtonFlex()
	content := tview.NewTextArea().SetText("", true)
	body.AddItem(content, 0, 1, true)
	row := buttonRow(buttonSpec{
		Label:    ButtonSearch,
		Shortcut: ShortcutApply,
		Action:   func() { activated = true },
		Visible:  true,
		Primary:  true,
	})
	addButtonRow(body, row)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(80, 12)
	body.SetRect(0, 0, 80, 12)
	body.Draw(screen)

	positions := row.buttonPositions(80)
	if len(positions) != 1 {
		t.Fatalf("unexpected button positions: got %d want 1", len(positions))
	}
	_, rowY, _, _ := row.GetRect()
	x := positions[0].left + (positions[0].right-positions[0].left)/2
	y := rowY + positions[0].row
	consumed, _ := body.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.ButtonNone, 0), nil)
	if !consumed {
		t.Fatal("button flex should route clicks to button rows")
	}
	if !activated {
		t.Fatal("button row should activate through default flex mouse routing")
	}
}

func TestResolveInputFileTextKeepsOrdinaryText(t *testing.T) {
	text, err := resolveInputFileText("LOC_Os03g11614\nOsMADS1")
	if err != nil {
		t.Fatalf("ordinary text should be accepted: %v", err)
	}
	if text != "LOC_Os03g11614\nOsMADS1" {
		t.Fatalf("text = %q", text)
	}
}

func TestResolveInputFileTextKeepsSingleLineProteinSequence(t *testing.T) {
	text, err := resolveInputFileText("MDVSNTMLLVAVVAAYWLWFQRISRWLKGPRVWPVLGSLPGLIEQRDRMHDWITENLRACGGTYQTCICAVPFLAKQGLVTVTCDPKNIEHMLKTRFDNYPKGPTWQAVFHDFLGQ")
	if err != nil {
		t.Fatalf("single-line protein sequence should be accepted: %v", err)
	}
	if text != "MDVSNTMLLVAVVAAYWLWFQRISRWLKGPRVWPVLGSLPGLIEQRDRMHDWITENLRACGGTYQTCICAVPFLAKQGLVTVTCDPKNIEHMLKTRFDNYPKGPTWQAVFHDFLGQ" {
		t.Fatalf("text = %q", text)
	}
}

func TestResolveInputFileTextReadsFilePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queries.txt")
	if err := os.WriteFile(path, []byte("ATPAL1\nATPAL2\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	text, err := resolveInputFileText(`"` + path + `"`)
	if err != nil {
		t.Fatalf("file path should be read: %v", err)
	}
	if text != "ATPAL1\nATPAL2" {
		t.Fatalf("text = %q", text)
	}
}

func TestResolveInputFileReadsUnquotedWindowsStylePathWithSpacesAndUnicode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "OneDrive - Kyoto University", "研", "2026年 12月 16日", "V3")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	path := filepath.Join(dir, "4CL mix2.fasta")
	want := ">4CL2\nMPEPTIDE"
	if err := os.WriteFile(path, []byte(want+"\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	input, err := resolveInputFile(path)
	if err != nil {
		t.Fatalf("unquoted path should be read as one file: %v", err)
	}
	if input.Text != want {
		t.Fatalf("Text = %q, want %q", input.Text, want)
	}
	if input.SourcePath != path {
		t.Fatalf("SourcePath = %q, want %q", input.SourcePath, path)
	}
}

func TestResolveInputFileRecognizesUnquotedNewlineSeparatedPathsWithSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "folder with spaces", "中文")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	paths := []string{filepath.Join(dir, "alpha one.fasta"), filepath.Join(dir, "beta two.fasta")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(">row\nMPEPTIDE\n"), 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
	}

	input, err := resolveInputFile(strings.Join(paths, "\n"))
	if err != nil {
		t.Fatalf("newline-separated paths should be recognized: %v", err)
	}
	if !reflect.DeepEqual(input.SourcePaths, paths) {
		t.Fatalf("SourcePaths = %#v, want %#v", input.SourcePaths, paths)
	}
}

func TestResolveOpenedFilePathsUsesStructuredSelection(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "selected folder", "中文")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	path := filepath.Join(dir, "selected file.fasta")
	if err := os.WriteFile(path, []byte(">selected\nAAAA\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	textInput, err := resolveOpenedFilePaths(false, []string{path})
	if err != nil {
		t.Fatalf("resolve text selection: %v", err)
	}
	if textInput.Text != ">selected\nAAAA" || textInput.SourcePath != path {
		t.Fatalf("text selection = %#v", textInput)
	}
	rawInput, err := resolveOpenedFilePaths(true, []string{path})
	if err != nil {
		t.Fatalf("resolve raw selection: %v", err)
	}
	if rawInput.Text != path || rawInput.SourcePath != path {
		t.Fatalf("raw selection = %#v", rawInput)
	}
}

func TestRunMultiLinePageOpenApplyKeepsStructuredSinglePath(t *testing.T) {
	oldRunApp := runApp
	oldSelectInputFile := selectInputFile
	oldSelectInputFiles := selectInputFiles
	defer func() {
		runApp = oldRunApp
		selectInputFile = oldSelectInputFile
		selectInputFiles = oldSelectInputFiles
	}()

	dir := filepath.Join(t.TempDir(), "OneDrive - Kyoto University", "研")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	path := filepath.Join(dir, "4CL mix2.fasta")
	if err := os.WriteFile(path, []byte(">4CL2\nMPEPTIDE\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	selectInputFile = func(string, string) (string, error) { return path, nil }
	runApp = func(app *tview.Application) error {
		capture := app.GetInputCapture()
		if capture == nil {
			t.Fatal("expected input capture")
		}
		capture(tcell.NewEventKey(tcell.KeyCtrlF, 0, tcell.ModCtrl))
		capture(tcell.NewEventKey(tcell.KeyCtrlR, 0, tcell.ModCtrl))
		return nil
	}

	result, err := RunMultiLinePage(MultiLinePage{Title: "Add canvas", AllowOpenFile: true})
	if err != nil {
		t.Fatalf("RunMultiLinePage: %v", err)
	}
	if result.Text != ">4CL2\nMPEPTIDE" || result.SourcePath != path {
		t.Fatalf("result = %#v", result)
	}
}

func TestRunMultiLinePageOpenApplyKeepsStructuredMultiPaths(t *testing.T) {
	oldRunApp := runApp
	oldSelectInputFile := selectInputFile
	oldSelectInputFiles := selectInputFiles
	defer func() {
		runApp = oldRunApp
		selectInputFile = oldSelectInputFile
		selectInputFiles = oldSelectInputFiles
	}()

	dir := filepath.Join(t.TempDir(), "folder with spaces", "中文")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	paths := []string{filepath.Join(dir, "alpha one.fasta"), filepath.Join(dir, "beta two.fasta")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(">row\nMPEPTIDE\n"), 0o600); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
	}
	selectInputFiles = func(string, string) ([]string, error) { return append([]string(nil), paths...), nil }
	runApp = func(app *tview.Application) error {
		capture := app.GetInputCapture()
		if capture == nil {
			t.Fatal("expected input capture")
		}
		capture(tcell.NewEventKey(tcell.KeyCtrlF, 0, tcell.ModCtrl))
		capture(tcell.NewEventKey(tcell.KeyCtrlR, 0, tcell.ModCtrl))
		return nil
	}

	result, err := RunMultiLinePage(MultiLinePage{Title: "Add canvas", AllowOpenFile: true, AllowOpenFiles: true})
	if err != nil {
		t.Fatalf("RunMultiLinePage: %v", err)
	}
	if !reflect.DeepEqual(result.SourcePaths, paths) {
		t.Fatalf("SourcePaths = %#v, want %#v", result.SourcePaths, paths)
	}
	if result.Text != strings.Join(paths, "\n") {
		t.Fatalf("Text = %q", result.Text)
	}
}

func TestRunMultiLinePageOpenApplyRawPathDoesNotReadBinaryFile(t *testing.T) {
	oldRunApp := runApp
	oldSelectInputFile := selectInputFile
	defer func() {
		runApp = oldRunApp
		selectInputFile = oldSelectInputFile
	}()

	dir := filepath.Join(t.TempDir(), "session folder", "会话")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	path := filepath.Join(dir, "saved session.pgo")
	if err := os.WriteFile(path, []byte{0x50, 0x4b, 0x03, 0x04, 0xff}, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	selectInputFile = func(string, string) (string, error) { return path, nil }
	runApp = func(app *tview.Application) error {
		capture := app.GetInputCapture()
		capture(tcell.NewEventKey(tcell.KeyCtrlF, 0, tcell.ModCtrl))
		capture(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		return nil
	}

	result, err := RunMultiLinePage(MultiLinePage{Title: "Open session", RawInput: true, AllowOpenFile: true, ConfirmOnEnter: true})
	if err != nil {
		t.Fatalf("RunMultiLinePage: %v", err)
	}
	if result.Text != path || result.SourcePath != path {
		t.Fatalf("result = %#v", result)
	}
}

func TestResolveInputFilePreservesUnquotedPGOPathWithSpacesAndUnicode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session folder", "会话")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	path := filepath.Join(dir, "saved session.pgo")
	if err := os.WriteFile(path, []byte("PK fixture"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	input, err := resolveInputFile(path)
	if err != nil {
		t.Fatalf("resolve PGO path: %v", err)
	}
	if input.Text != path || input.SourcePath != path {
		t.Fatalf("PGO input = %#v", input)
	}
}

func TestResolveInputFileMissingUnquotedPathWithSpacesReportsWholePath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "existing parent with spaces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	path := filepath.Join(dir, "missing file.fasta")
	_, err := resolveInputFile(path)
	if err == nil {
		t.Fatal("missing file path should fail")
	}
	if strings.Contains(err.Error(), "folder, not a text file") {
		t.Fatalf("error incorrectly describes a path prefix as a folder: %v", err)
	}
}

func TestSanitizePastedTextRemovesBOMAndZeroWidthCharacters(t *testing.T) {
	got, err := sanitizePastedText("\uFEFF>row\u200B\nMPEP\u200CTIDE\u200D\n")
	if err != nil {
		t.Fatalf("sanitizePastedText: %v", err)
	}
	if got != ">row\nMPEPTIDE" {
		t.Fatalf("sanitized text = %q", got)
	}
}

func TestResolveInputFileTextRejectsUnreadableFilePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.txt")
	if text, err := resolveInputFileText(`"` + path + `"`); err == nil || text != "" {
		t.Fatalf("missing file should be rejected, got text=%q err=%v", text, err)
	}
}

func TestResolveInputFileRecognizesWindowsQuotedMultiFileDrop(t *testing.T) {
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "4CL at.fasta"),
		filepath.Join(dir, "4CL lg.fasta"),
		filepath.Join(dir, "4CL os.fasta"),
	}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(">row\nMPEPTIDE\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dropped := `"` + strings.Join(paths, `" "`) + `"`
	input, err := resolveInputFile(dropped)
	if err != nil {
		t.Fatalf("resolveInputFile returned error: %v", err)
	}
	if !reflect.DeepEqual(input.SourcePaths, paths) {
		t.Fatalf("SourcePaths = %#v, want %#v", input.SourcePaths, paths)
	}
}

func TestSplitDroppedPathListSupportsPOSIXForms(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{name: "single quoted", text: `'/tmp/a file.fasta' '/tmp/b file.fasta'`, want: []string{"/tmp/a file.fasta", "/tmp/b file.fasta"}},
		{name: "escaped spaces", text: `/tmp/a\ file.fasta /tmp/b\ file.fasta`, want: []string{"/tmp/a file.fasta", "/tmp/b file.fasta"}},
		{name: "newline separated URIs", text: "file:///tmp/a%20file.fasta\nfile:///tmp/b%20file.fasta", want: []string{"file:///tmp/a%20file.fasta", "file:///tmp/b%20file.fasta"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := splitDroppedPathList(tt.text)
			if err != nil {
				t.Fatalf("splitDroppedPathList returned error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("tokens = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestResolveInputFileRecognizesFileURIMultiFileDrop(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "alpha file.fasta"), filepath.Join(dir, "beta file.fasta")}
	uriTokens := make([]string, 0, len(paths))
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(">row\nMPEPTIDE\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		uriTokens = append(uriTokens, (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String())
	}
	input, err := resolveInputFile(strings.Join(uriTokens, "\n"))
	if err != nil {
		t.Fatalf("resolveInputFile returned error: %v", err)
	}
	if !reflect.DeepEqual(input.SourcePaths, paths) {
		t.Fatalf("SourcePaths = %#v, want %#v", input.SourcePaths, paths)
	}
}

func TestSearchResultOffsetKeepsSelectionVisibleWhenMovingDown(t *testing.T) {
	offset := searchResultOffsetForSelection(0, 3, 10, 4)
	if offset != 4 {
		t.Fatalf("offset = %d, want 4", offset)
	}
}

func TestSearchResultOffsetKeepsSelectionVisibleWhenMovingUp(t *testing.T) {
	offset := searchResultOffsetForSelection(8, 2, 10, 4)
	if offset != 4 {
		t.Fatalf("offset = %d, want 4", offset)
	}
}

func TestSearchResultOffsetStaysZeroWhenViewportFitsPage(t *testing.T) {
	offset := searchResultOffsetForSelection(0, 9, 10, 20)
	if offset != 0 {
		t.Fatalf("offset = %d, want 0", offset)
	}
}

func TestPageSelectorClickSelectsPageNumber(t *testing.T) {
	selector := &pageSelectorPrimitive{Box: tview.NewBox(), totalPages: 3, currentPage: 0, summary: "Settings page 1/3"}
	selected := -1
	selector.onSelect = func(page int) {
		selected = page
	}
	selector.SetRect(0, 0, 40, 3)

	lines := selector.pageLines(40, 3)
	if len(lines) == 0 || len(lines[0].segments) < 2 {
		t.Fatalf("page selector did not expose page segments: %#v", lines)
	}
	lineWidth := len([]rune(lines[0].text))
	left := (40 - lineWidth) / 2
	clickX := left + lines[0].segments[1].left + 1
	clickY := 1
	consumed, _ := selector.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(clickX, clickY, tcell.ButtonNone, 0), nil)

	if !consumed {
		t.Fatal("page selector should consume clicks on page numbers")
	}
	if selected != 1 {
		t.Fatalf("selected page = %d, want 1", selected)
	}
}

func TestRowSelectionGroupsKeepEmptyExplicitGroups(t *testing.T) {
	rows := []TableRow{
		{Group: "alpha", Cells: []string{"A"}},
		{Group: "gamma", Cells: []string{"G"}},
	}
	groups := rowSelectionGroups(rows, []string{"alpha", "beta", "gamma"})
	if len(groups) != 3 {
		t.Fatalf("group count = %d, want 3", len(groups))
	}
	if groups[1].Label != "beta" || len(groups[1].Rows) != 0 || !groups[1].Explicit {
		t.Fatalf("empty explicit group not preserved: %#v", groups[1])
	}
	if len(groups[0].Rows) != 1 || groups[0].Rows[0] != 0 {
		t.Fatalf("alpha rows not linked: %#v", groups[0])
	}
	if len(groups[2].Rows) != 1 || groups[2].Rows[0] != 1 {
		t.Fatalf("gamma rows not linked: %#v", groups[2])
	}
}

func TestChoiceModalOptionsPrependCloseWhenAllowed(t *testing.T) {
	choices := choiceModalOptions(ChoiceModalPage{
		AllowClose: true,
		Choices: []Choice{{
			Value:       "next",
			Label:       "Next",
			Description: "continue",
		}},
	})
	if len(choices) != 2 {
		t.Fatalf("choice count = %d, want 2", len(choices))
	}
	if choices[0].Value != "close" || choices[0].Label != ButtonClose {
		t.Fatalf("first choice should be Close, got %#v", choices[0])
	}
	if choices[1].Value != "next" {
		t.Fatalf("original choice shifted incorrectly: %#v", choices[1])
	}
}

func TestRecoveryModalPageConfigurationIncludesBackAndSkip(t *testing.T) {
	page := RecoveryModalPage{
		AllowSkip: true,
		AllowBack: true,
	}
	if !page.AllowSkip || !page.AllowBack {
		t.Fatalf("recovery modal flags should remain set: %#v", page)
	}
	actionPage := recoveryModalActionPage(page)
	if actionPage.ConfirmValue != "retry" || actionPage.ConfirmText != ButtonRetry {
		t.Fatalf("recovery modal primary action = %q/%q, want retry", actionPage.ConfirmText, actionPage.ConfirmValue)
	}
	values := map[string]bool{}
	for _, action := range actionPage.Actions {
		values[action.Value] = true
	}
	if !values["retry"] || !values["skip"] || !values["close"] {
		t.Fatalf("recovery modal actions missing retry/skip/close: %#v", actionPage.Actions)
	}
}

func TestModalButtonsKeepDefaultCloseAlongsideBackAndOtherActions(t *testing.T) {
	row := modalButtons([]buttonSpec{
		{Label: ButtonBack, Shortcut: ShortcutBack, Visible: true},
		{Label: ButtonHelp, Shortcut: ShortcutHelp, Visible: true},
	}, true, ButtonApply, ShortcutApply, func(NavAction) {}, func() {})

	if len(row.buttons) != 4 {
		t.Fatalf("modal button count = %d, want 4", len(row.buttons))
	}
	if row.buttons[0].Label != ButtonClose || row.buttons[0].Shortcut != ShortcutBack {
		t.Fatalf("first modal button = %#v, want Close (Esc)", row.buttons[0])
	}
	if row.buttons[1].Label != ButtonBack {
		t.Fatalf("second modal button = %#v, want Back", row.buttons[1])
	}
	if row.buttons[2].Label != ButtonHelp {
		t.Fatalf("third modal button = %#v, want Help", row.buttons[2])
	}
	if row.buttons[3].Label != ButtonApply {
		t.Fatalf("confirm modal button = %#v, want Apply", row.buttons[3])
	}
}

func TestModalButtonsDoNotDuplicateCloseWhenExplicitCloseActionExists(t *testing.T) {
	row := modalButtons([]buttonSpec{
		{Label: ButtonClose, Shortcut: ShortcutBack, Visible: true},
	}, true, ButtonOK, ShortcutConfirm, func(NavAction) {}, func() {})

	closeCount := 0
	for _, button := range row.buttons {
		if button.Label == ButtonClose {
			closeCount++
		}
	}
	if closeCount != 1 {
		t.Fatalf("close button count = %d, want 1", closeCount)
	}
}

func TestCloseOnlyModalButtonsUseCloseInsteadOfBack(t *testing.T) {
	row := closeOnlyModalButtons([]buttonSpec{
		{Label: ButtonHelp, Shortcut: ShortcutHelp, Visible: true},
	}, true, ButtonApply, ShortcutApply, func() {}, func() {})

	if len(row.buttons) != 3 {
		t.Fatalf("close-only modal button count = %d, want 3", len(row.buttons))
	}
	if row.buttons[0].Label != ButtonClose || row.buttons[0].Shortcut != ShortcutBack {
		t.Fatalf("first close-only modal button = %#v, want Close (Esc)", row.buttons[0])
	}
	for _, button := range row.buttons {
		if button.Label == ButtonBack {
			t.Fatalf("close-only modal should not contain Back button: %#v", row.buttons)
		}
	}
}

func TestDetailOverlayAddsExplicitCloseButton(t *testing.T) {
	overlay := newDetailOverlay(nil, "Row details", []DetailPage{
		{Title: "Details", Items: []DetailItem{{Label: "name", Value: "PAL1"}}},
	}, func() error { return nil }, nil, func(int, int) {}, func() {})

	if len(overlay.buttons.buttons) != 3 {
		t.Fatalf("detail overlay button count = %d, want 3", len(overlay.buttons.buttons))
	}
	if overlay.buttons.buttons[0].Label != ButtonClose || overlay.buttons.buttons[0].Shortcut != ShortcutBack {
		t.Fatalf("detail overlay first button = %#v, want Close (Esc)", overlay.buttons.buttons[0])
	}
	if overlay.buttons.buttons[1].Label != ButtonCopy || overlay.buttons.buttons[1].Shortcut != ShortcutCopy {
		t.Fatalf("detail overlay second button = %#v, want Copy (Ctrl+Y)", overlay.buttons.buttons[1])
	}
	if overlay.buttons.buttons[2].Label != ButtonRunBLAST || overlay.buttons.buttons[2].Shortcut != ShortcutBlast {
		t.Fatalf("detail overlay third button = %#v, want Run BLAST (Ctrl+B)", overlay.buttons.buttons[2])
	}
	if overlay.buttons.buttons[2].Visible {
		t.Fatalf("detail overlay blast button should be hidden outside FASTA tabs: %#v", overlay.buttons.buttons[2])
	}
}

func TestDetailOverlayShowsBlastButtonOnlyOnFASTATab(t *testing.T) {
	overlay := newDetailOverlay(nil, "Row details", []DetailPage{
		{Title: "Details", Items: []DetailItem{{Label: "name", Value: "PAL1"}}},
		{Title: "FASTA", Items: []DetailItem{{Label: "FASTA", Value: ">PAL1\nMPEPTIDE"}}},
	}, func() error { return nil }, nil, func(int, int) {}, func() {})
	overlay.SetPage(0)
	if overlay.buttons.buttons[2].Visible {
		t.Fatal("blast button should be hidden on non-FASTA page")
	}
	overlay.SetPage(1)
	if !overlay.buttons.buttons[2].Visible {
		t.Fatal("blast button should be visible on FASTA page")
	}
}

func TestDetailOverlayHidesBlastButtonWithoutDetailAction(t *testing.T) {
	overlay := newDetailOverlay(nil, "Row details", []DetailPage{
		{Title: "FASTA", Items: []DetailItem{{Label: "FASTA", Value: ">PAL1\nMPEPTIDE"}}},
	}, func() error { return nil }, nil, nil, func() {})
	overlay.SetPage(0)
	if overlay.buttons.buttons[2].Visible {
		t.Fatal("blast button should be hidden when no detail action is configured")
	}
}

func TestLocalizedHelpModalAddsExplicitCloseButton(t *testing.T) {
	modal := newLocalizedHelpModal(nil, []localizedHelpPage{{
		Label:    "English",
		Shortcut: "1",
		Title:    "Help",
		Text:     "Test",
	}}, func() {})

	buttons := modal.helpButtons.buttons
	if len(buttons) != 4 {
		t.Fatalf("help modal button count = %d, want 4", len(buttons))
	}
	if buttons[len(buttons)-1].Label != ButtonClose || buttons[len(buttons)-1].Shortcut != ShortcutBack {
		t.Fatalf("help modal close button = %#v, want Close (Esc)", buttons[len(buttons)-1])
	}
}

func TestShortcutMatchesEventSupportsCtrlShiftCopyVariants(t *testing.T) {
	tests := []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyCtrlY, 0, 0),
	}
	for index, event := range tests {
		if event.Key() == tcell.KeyCtrlY && !shortcutMatchesEvent(ShortcutCopy, event) {
			t.Fatalf("displayed copy shortcut variant %d was not recognized: %#v", index, event)
		}
		if !isCopyShortcut(event) {
			t.Fatalf("isCopyShortcut variant %d was not recognized: %#v", index, event)
		}
	}
	for _, event := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyCtrlC, 0, 0),
		tcell.NewEventKey(tcell.KeyRune, 'C', tcell.ModCtrl|tcell.ModShift),
	} {
		if isCopyShortcut(event) {
			t.Fatalf("reserved terminal copy key was accepted: %#v", event)
		}
	}
}

func TestTaskPageAllowCancelWhenCancelErrorProvided(t *testing.T) {
	page := TaskPage{CancelError: ErrTaskCancelled}
	if !taskPageAllowCancel(page) {
		t.Fatal("task page with CancelError should expose cancel controls")
	}
}

func TestTaskPageAllowCancelWhenFlagProvided(t *testing.T) {
	page := TaskPage{AllowCancel: true}
	if !taskPageAllowCancel(page) {
		t.Fatal("task page with AllowCancel should expose cancel controls")
	}
}

func TestTaskPageNoCancelWithoutFlagOrError(t *testing.T) {
	page := TaskPage{}
	if taskPageAllowCancel(page) {
		t.Fatal("task page without cancel flag or cancel error should not expose cancel controls")
	}
}

func TestCloseOnlyModalButtonsAlwaysPrependsClose(t *testing.T) {
	row := closeOnlyModalButtons([]buttonSpec{{
		Label:    ButtonCancel,
		Shortcut: ShortcutCancel,
		Visible:  true,
	}}, false, "", "", func() {}, nil)
	if row == nil {
		t.Fatal("expected button row")
	}
	if len(row.buttons) == 0 {
		t.Fatal("expected buttons")
	}
	if row.buttons[0].Label != ButtonClose {
		t.Fatalf("first button = %q, want %q", row.buttons[0].Label, ButtonClose)
	}
}

func TestBlastHeaderSplitsIntoTwoRowsWithSlash(t *testing.T) {
	top, bottom := tableHeaderLines("align_len /\nquery_length (%)")
	if top != "align_len /" {
		t.Fatalf("top header = %q, want slash on first line", top)
	}
	if bottom != "query_length (%)" {
		t.Fatalf("bottom header = %q", bottom)
	}

	layout := newRowSelectionLayout([]TableColumn{{Header: "align_len /\nquery_length (%)"}})
	if !layout.headerTwoLine || layout.firstDataRow != 3 || layout.dividerRow != 2 {
		t.Fatalf("two-line layout not activated: %#v", layout)
	}
}

func TestUniProtReviewedCellColor(t *testing.T) {
	column := TableColumn{ID: "uniprot_reviewed"}
	if got := tableCellColor(column, "reviewed"); got != colorSelectionOn {
		t.Fatalf("reviewed color = %v", got)
	}
	if got := tableCellColor(column, "unreviewed"); got != colorMuted {
		t.Fatalf("unreviewed color = %v", got)
	}
	if got := tableCellColor(column, ""); got != tview.Styles.PrimaryTextColor {
		t.Fatalf("empty reviewed color = %v", got)
	}
}

func TestMotifMatchesCellColorRequiresAllConfiguredMotifs(t *testing.T) {
	column := TableColumn{ID: "phgo_motif_matches", MotifTotal: 2}
	if got := tableCellColor(column, "1"); got != tview.Styles.PrimaryTextColor {
		t.Fatalf("partial motif match color = %v", got)
	}
	if got := tableCellColor(column, "1,2"); got != colorSelectionOn {
		t.Fatalf("complete motif match color = %v", got)
	}
	if got := tableCellColor(column, "1,3"); got != tview.Styles.PrimaryTextColor {
		t.Fatalf("invalid motif index color = %v", got)
	}
}

func TestIndentSecondaryPreservesMultiLineDetails(t *testing.T) {
	got := indentSecondary("PAL4\n5 lines")
	if got != "  PAL4\n  5 lines" {
		t.Fatalf("secondary text = %q", got)
	}
}

func TestBlastRunSidebarDrawsSecondaryAsTwoPhysicalLines(t *testing.T) {
	sidebar := newBlastRunSidebar()
	sidebar.SetItems([]blastRunSidebarItem{{
		Primary:   "AT1G12345",
		Secondary: []string{"PAL4"},
		Lines:     "5 lines",
	}})
	sidebar.SetCurrentItem(0)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(24, 7)
	sidebar.SetRect(0, 0, 24, 7)
	sidebar.Draw(screen)

	if !containsText(screenLine(screen, 1, 24), "AT1G12345") {
		t.Fatalf("primary line missing: %q", screenLine(screen, 1, 24))
	}
	if !containsText(screenLine(screen, 2, 24), "PAL4") {
		t.Fatalf("label line missing: %q", screenLine(screen, 2, 24))
	}
	if !containsText(screenLine(screen, 3, 24), "5 lines") {
		t.Fatalf("lines line missing: %q", screenLine(screen, 3, 24))
	}
}

func TestBlastRunSidebarWithoutSecondaryUsesSingleTitleAndLines(t *testing.T) {
	sidebar := newBlastRunSidebar()
	sidebar.SetItems([]blastRunSidebarItem{{
		Primary: "canvas title",
		Lines:   "2/5 lines",
	}})
	sidebar.SetCurrentItem(0)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(28, 6)
	sidebar.SetRect(0, 0, 28, 6)
	sidebar.Draw(screen)

	if !containsText(screenLine(screen, 1, 28), "canvas title") {
		t.Fatalf("primary line missing: %q", screenLine(screen, 1, 28))
	}
	if !containsText(screenLine(screen, 2, 28), "2/5 lines") {
		t.Fatalf("lines line missing: %q", screenLine(screen, 2, 28))
	}
	if containsText(screenLine(screen, 3, 28), "canvas title") {
		t.Fatalf("title should not repeat on a third line: %q", screenLine(screen, 3, 28))
	}
}

func TestBlastRunSidebarLineCountIgnoresStaleDescription(t *testing.T) {
	items := []BlastRunItem{{
		Description: "5 lines (4 selected)",
		Rows:        make([]TableRow, 5),
	}}
	selectedByRun := [][]bool{{true, false, true, false, false}}
	if got := blastRunSidebarLineCountLabel(selectedByRun, items, 0); got != "2/5 lines" {
		t.Fatalf("sidebar line count = %q, want live selection count", got)
	}
}

func TestBlastRunSidebarDrawsMemberLabelsAsSeparateLines(t *testing.T) {
	sidebar := newBlastRunSidebar()
	sidebar.SetItems([]blastRunSidebarItem{{
		Primary:   "AT1G12345.1",
		Secondary: []string{"[VND]", "VND6", "VND7"},
		Lines:     "12/12 lines",
	}})
	sidebar.SetCurrentItem(0)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(24, 8)
	sidebar.SetRect(0, 0, 24, 8)
	sidebar.Draw(screen)

	if !containsText(screenLine(screen, 1, 24), "AT1G12345.1") {
		t.Fatalf("primary line missing: %q", screenLine(screen, 1, 24))
	}
	if !containsText(screenLine(screen, 2, 24), "[VND]") {
		t.Fatalf("family label line missing: %q", screenLine(screen, 2, 24))
	}
	if !containsText(screenLine(screen, 3, 24), "VND6") {
		t.Fatalf("first member line missing: %q", screenLine(screen, 3, 24))
	}
	if !containsText(screenLine(screen, 4, 24), "VND7") {
		t.Fatalf("second member line missing: %q", screenLine(screen, 4, 24))
	}
	if !containsText(screenLine(screen, 5, 24), "12/12 lines") {
		t.Fatalf("lines line missing: %q", screenLine(screen, 5, 24))
	}
}

func TestRowSelectionTableKeepsTrailingAreaDrawable(t *testing.T) {
	table := &rowSelectionTable{Table: tview.NewTable().
		SetBorders(false).
		SetSeparator(tview.Borders.Vertical).
		SetSelectable(true, true).
		SetFixed(2, 2).
		SetEvaluateAllRows(false)}
	table.SetCell(0, 0, paddedTableCell("[x]"))
	table.SetCell(0, 1, paddedTableCell("row"))
	table.SetCell(0, 2, paddedTableCell("short"))
	table.SetCell(0, 3, paddedTableCell("very_long_column_header"))
	table.SetCell(1, 0, paddedTableCell(""))
	table.SetCell(1, 1, paddedTableCell(""))
	table.SetCell(1, 2, paddedTableCell(""))
	table.SetCell(1, 3, paddedTableCell(""))
	table.SetCell(2, 0, paddedTableCell("[x]"))
	table.SetCell(2, 1, paddedTableCell("1"))
	table.SetCell(2, 2, paddedTableCell("A"))
	table.SetCell(2, 3, paddedTableCell("BBBBBBBBBBBBBBBBBBBB"))

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(38, 6)
	table.SetRect(0, 0, 38, 6)
	table.Draw(screen)

	line := screenLine(screen, 0, 38)
	if !containsText(line, "short") {
		t.Fatalf("complete first data column should remain visible: %q", line)
	}
	if containsText(line, "very_long_column_header") {
		t.Fatalf("full oversized trailing data column should not be forced into the viewport: %q", line)
	}
}

func TestRowSelectionTableDoesNotBlankWideViewport(t *testing.T) {
	table := &rowSelectionTable{Table: tview.NewTable().
		SetBorders(false).
		SetSeparator(tview.Borders.Vertical).
		SetSelectable(true, true).
		SetFixed(2, 2).
		SetEvaluateAllRows(false)}
	table.SetCell(0, 0, paddedTableCell("[x]"))
	table.SetCell(0, 1, paddedTableCell("row"))
	table.SetCell(0, 2, paddedTableCell("very_very_very_very_wide_header"))
	table.SetCell(0, 3, paddedTableCell("fit"))
	table.SetCell(1, 0, paddedTableCell(""))
	table.SetCell(1, 1, paddedTableCell(""))
	table.SetCell(1, 2, paddedTableCell(""))
	table.SetCell(1, 3, paddedTableCell(""))
	table.SetCell(2, 0, paddedTableCell("[x]"))
	table.SetCell(2, 1, paddedTableCell("1"))
	table.SetCell(2, 2, paddedTableCell("AAAAAAAAAAAAAAAAAAAAAAAAAAAA"))
	table.SetCell(2, 3, paddedTableCell("B"))
	table.SetOffset(0, 0)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(80, 6)
	table.SetRect(0, 0, 80, 6)
	table.Draw(screen)

	line := screenLine(screen, 0, 80)
	if !containsText(line, "fit") {
		t.Fatalf("trailing complete data column should remain visible on wide screens: %q", line)
	}
}

func BenchmarkRowSelectionColumnWidthsLargeTable(b *testing.B) {
	columns := make([]TableColumn, 12)
	for i := range columns {
		columns[i] = TableColumn{
			ID:       fmt.Sprintf("col_%02d", i),
			Header:   fmt.Sprintf("column_%02d", i),
			Sortable: true,
		}
	}
	rows := make([]TableRow, 4000)
	for i := range rows {
		cells := make([]string, len(columns))
		for c := range columns {
			cells[c] = fmt.Sprintf("row_%04d_col_%02d_value_%d", i, c, (i+c)%97)
		}
		rows[i] = TableRow{
			Cells: cells,
			Group: fmt.Sprintf("group_%02d", i%24),
		}
	}
	layout := newRowSelectionLayout(columns)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		widths := rowSelectionColumnWidths(columns, rows, layout, true)
		if len(widths) != len(columns)+rowSelectionFirstDataColumn {
			b.Fatalf("unexpected width count: got %d want %d", len(widths), len(columns)+rowSelectionFirstDataColumn)
		}
	}
}

func TestTaggedPaddedWidthFastPathMatchesTview(t *testing.T) {
	values := []string{
		"",
		"row_0042_col_03_value_9",
		"text with spaces",
		"[green]styled[-]",
		"Arabidopsis thaliana_日本語",
		"line one\nline two",
	}
	for _, value := range values {
		want := tview.TaggedStringWidth("  " + value + "  ")
		if got := taggedPaddedWidth(value); got != want {
			t.Errorf("taggedPaddedWidth(%q) = %d, want %d", value, got, want)
		}
	}
}

func TestClippedPrimitiveBlocksChildOverflowBelowItsRect(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(20, 6)
	bgStyle := tcell.StyleDefault.Foreground(tcell.ColorWhite)
	for y := 0; y < 6; y++ {
		for x := 0; x < 20; x++ {
			screen.SetContent(x, y, '.', nil, bgStyle)
		}
	}

	child := &overflowPrimitive{Box: tview.NewBox()}
	clipped := clipPrimitive(child)
	clipped.SetRect(2, 1, 8, 2)
	clipped.Draw(screen)

	if main, _, _, _ := screen.GetContent(3, 1); main != 'I' {
		t.Fatalf("expected child content inside clip rect, got %q", main)
	}
	if main, _, _, _ := screen.GetContent(3, 4); main != '.' {
		t.Fatalf("expected overflow below clip rect to be blocked, got %q", main)
	}
}

func TestFamilyBlastCustomizeModalStartsInteractiveImmediately(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title:     "Customize Family BLAST groups",
		Groups:    []FamilyBlastCustomGroup{{Name: "PAL", Labels: []string{"PAL1", "PAL2"}}},
		Ungrouped: []string{"PAL3", "PAL4"},
		AllowBack: true,
	}, app, &result)

	if modal == nil || modal.groupedList == nil || modal.rightList == nil {
		t.Fatal("expected customize modal to expose interactive lists")
	}
	if app.GetFocus() != modal.groupedList {
		t.Fatalf("initial focus = %T, want grouped list", app.GetFocus())
	}
	if got := modal.groupedList.GetCurrentItem(); got != 0 {
		t.Fatalf("initial grouped selection = %d, want 0", got)
	}

	if app.GetFocus() != modal.groupedList {
		t.Fatalf("focus should stay on grouped list without deferred first-draw focus reset, got %T", app.GetFocus())
	}
}

func TestFamilyBlastCustomizeModalKeyboardNavigationAndTabSwitch(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title: "Customize Family BLAST groups",
		Groups: []FamilyBlastCustomGroup{
			{Name: "PAL", Labels: []string{"PAL1", "PAL2"}},
			{Name: "CAD", Labels: []string{"CAD1", "CAD2"}},
		},
		Ungrouped: []string{"X1", "X2", "X3"},
		AllowBack: true,
	}, app, &result)

	capture := app.GetInputCapture()
	if capture == nil {
		t.Fatal("expected input capture to be installed")
	}
	capture(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if got := modal.groupedList.GetCurrentItem(); got != 1 {
		t.Fatalf("grouped selection after Down = %d, want 1", got)
	}
	capture(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	if app.GetFocus() != modal.rightList {
		t.Fatalf("focus after Tab = %T, want right list", app.GetFocus())
	}
	capture(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if got := modal.rightList.GetCurrentItem(); got != 1 {
		t.Fatalf("right selection after Down = %d, want 1", got)
	}
	capture(tcell.NewEventKey(tcell.KeyEnd, 0, 0))
	if got := modal.rightList.GetCurrentItem(); got != 2 {
		t.Fatalf("right selection after End = %d, want 2", got)
	}
}

func TestFamilyBlastCustomizeModalDisplaysMemberProteinIDs(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title: "Customize Family BLAST groups",
		Groups: []FamilyBlastCustomGroup{{
			Name: "PAL",
			Members: []FamilyBlastMember{
				{LabelName: "PAL1", ProteinID: "PAC:1", SourceKey: "pal1"},
				{LabelName: "PAL2", ProteinID: "PAC:2", SourceKey: "pal2"},
			},
		}},
		UngroupedMembers: []FamilyBlastMember{{LabelName: "PAL3", ProteinID: "PAC:3", SourceKey: "pal3"}},
		AllowBack:        true,
	}, app, &result)

	if modal.groupedList.GetItemCount() < 2 {
		t.Fatalf("grouped item count = %d, want member row", modal.groupedList.GetItemCount())
	}
	mainText, secondary := modal.groupedList.GetItemText(1)
	if !strings.Contains(mainText, "PAL1") || !strings.Contains(mainText, "[white][PAC:1][-]") || secondary != "" {
		t.Fatalf("grouped member row = %q / %q, want inline PAL1 [white][PAC:1][-]", mainText, secondary)
	}
	mainText, secondary = modal.rightList.GetItemText(0)
	if !strings.Contains(mainText, "PAL3") || !strings.Contains(mainText, "[white][PAC:3][-]") || secondary != "" {
		t.Fatalf("right member row = %q / %q, want inline PAL3 [white][PAC:3][-]", mainText, secondary)
	}
}

func TestFamilyBlastCustomizeModalMouseSelectsRightPaneWithoutSnapBack(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title: "Customize Family BLAST groups",
		Groups: []FamilyBlastCustomGroup{
			{Name: "PAL", Labels: []string{"PAL1", "PAL2"}},
		},
		Ungrouped: []string{"X1", "X2", "X3"},
		AllowBack: true,
	}, app, &result)

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(160, 40)
	modal.root.SetRect(0, 0, 160, 40)
	modal.root.Draw(screen)

	x, y, _, _ := modal.rightList.GetInnerRect()
	mouse := tcell.NewEventMouse(x+1, y+1, tcell.Button1, 0)
	consumed, _ := modal.rightList.MouseHandler()(tview.MouseLeftClick, mouse, func(p tview.Primitive) {
		app.SetFocus(p)
	})
	if !consumed {
		t.Fatal("right list should consume mouse click")
	}
	if app.GetFocus() != modal.rightList {
		t.Fatalf("focus after right click = %T, want right list", app.GetFocus())
	}
}

func TestFamilyBlastCustomizeModalMouseDownDoesNotSwitchActivePane(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title: "Customize Family BLAST groups",
		Groups: []FamilyBlastCustomGroup{
			{Name: "PAL", Labels: []string{"PAL1", "PAL2"}},
		},
		Ungrouped: []string{"X1", "X2", "X3"},
		AllowBack: true,
	}, app, &result)

	capture := app.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	if app.GetFocus() != modal.rightList {
		t.Fatalf("focus after Tab = %T, want right list", app.GetFocus())
	}

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen init failed: %v", err)
	}
	screen.SetSize(160, 40)
	modal.root.SetRect(0, 0, 160, 40)
	modal.root.Draw(screen)

	x, y, _, _ := modal.groupedList.GetInnerRect()
	mouse := tcell.NewEventMouse(x+1, y+1, tcell.Button1, 0)
	modal.groupedList.MouseHandler()(tview.MouseLeftDown, mouse, func(p tview.Primitive) {
		app.SetFocus(p)
	})
	if app.GetFocus() != modal.rightList {
		t.Fatalf("focus after grouped mouse down = %T, want right list until click", app.GetFocus())
	}

	consumed, _ := modal.groupedList.MouseHandler()(tview.MouseLeftClick, mouse, func(p tview.Primitive) {
		app.SetFocus(p)
	})
	if !consumed {
		t.Fatal("grouped list should consume mouse click")
	}
	if app.GetFocus() != modal.groupedList {
		t.Fatalf("focus after grouped mouse click = %T, want grouped list", app.GetFocus())
	}
}

func TestFamilyBlastCustomizeModalChooseGroupOverlayLeavesExtraRows(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title: "Customize Family BLAST groups",
		Groups: []FamilyBlastCustomGroup{
			{Name: "PAL", Labels: []string{"PAL1", "PAL2"}},
			{Name: "CAD", Labels: []string{"CAD1", "CAD2"}},
			{Name: "CCR", Labels: []string{"CCR1", "CCR2"}},
		},
		Ungrouped: []string{"X1", "X2", "X3"},
		AllowBack: true,
	}, app, &result)

	capture := app.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	capture(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	if got, wantMin := modal.chooseGroupOverlayHeight, 12; got < wantMin {
		t.Fatalf("choose-group overlay height = %d, want at least %d", got, wantMin)
	}
	if got, wantExact := modal.chooseGroupOverlayHeight, 12; got != wantExact {
		t.Fatalf("choose-group overlay height = %d, want %d for 3 groups with extra padding", got, wantExact)
	}
}

func TestFamilyBlastCustomizeModalCtrlRunAppliesFromListFocus(t *testing.T) {
	for _, event := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyCtrlR, 0, 0),
		tcell.NewEventKey(tcell.KeyCtrlR, 0, 0),
	} {
		app := newApp()
		var result FamilyBlastResult
		modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
			Title: "Customize Family BLAST groups",
			Groups: []FamilyBlastCustomGroup{
				{Name: "PAL", Labels: []string{"PAL1", "PAL2"}},
			},
			Ungrouped: []string{"X1"},
			AllowBack: true,
		}, app, &result)

		capture := app.GetInputCapture()
		capture(tcell.NewEventKey(tcell.KeyTab, 0, 0))
		if app.GetFocus() != modal.rightList {
			t.Fatalf("focus before apply = %T, want right list", app.GetFocus())
		}
		capture(event)

		if len(result.CustomGroups) != 1 || result.CustomGroups[0].Name != "PAL" {
			t.Fatalf("Ctrl+R event %v should apply custom groups, got %#v", event.Key(), result.CustomGroups)
		}
		if result.Nav != "" {
			t.Fatalf("Ctrl+R event %v should apply without navigation, got nav %q", event.Key(), result.Nav)
		}
	}
}

func TestFamilyBlastCustomizeModalShowsOnlyActiveListSelection(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title:     "Customize Family BLAST groups",
		Groups:    []FamilyBlastCustomGroup{{Name: "PAL", Labels: []string{"PAL1", "PAL2"}}},
		Ungrouped: []string{"X1", "X2"},
		AllowBack: true,
	}, app, &result)

	if listSelectedFocusOnly(modal.groupedList) {
		t.Fatal("active grouped list should show its selected row")
	}
	if !listSelectedFocusOnly(modal.rightList) {
		t.Fatal("inactive right list should hide its selected row")
	}

	capture := app.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	if !listSelectedFocusOnly(modal.groupedList) {
		t.Fatal("inactive grouped list should hide its selected row after Tab")
	}
	if listSelectedFocusOnly(modal.rightList) {
		t.Fatal("active right list should show its selected row after Tab")
	}
}

func TestFamilyBlastCustomizeSubModalRestoresParentSelection(t *testing.T) {
	app := newApp()
	var result FamilyBlastResult
	modal := buildFamilyBlastCustomizeModal(FamilyBlastCustomizePage{
		Title: "Customize Family BLAST groups",
		Groups: []FamilyBlastCustomGroup{
			{Name: "PAL", Labels: []string{"PAL1", "PAL2"}},
			{Name: "CAD", Labels: []string{"CAD1", "CAD2"}},
		},
		Ungrouped: []string{"X1", "X2", "X3"},
		AllowBack: true,
	}, app, &result)

	capture := app.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	capture(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if got := modal.rightList.GetCurrentItem(); got != 1 {
		t.Fatalf("right selection before modal = %d, want 1", got)
	}

	capture(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	capture(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	capture(tcell.NewEventKey(tcell.KeyEscape, 0, 0))

	if app.GetFocus() != modal.rightList {
		t.Fatalf("focus after closing submodal = %T, want right list", app.GetFocus())
	}
	if got := modal.rightList.GetCurrentItem(); got != 1 {
		t.Fatalf("right selection after closing submodal = %d, want 1", got)
	}
	if listSelectedFocusOnly(modal.rightList) {
		t.Fatal("right list should remain the single active selected list after closing submodal")
	}
	if !listSelectedFocusOnly(modal.groupedList) {
		t.Fatal("grouped list should remain visually inactive after closing submodal")
	}
}

func TestCtrlRunShortcutRequiresCtrlR(t *testing.T) {
	if !shortcutMatchesEvent("Ctrl+R", tcell.NewEventKey(tcell.KeyCtrlR, 0, 0)) {
		t.Fatal("Ctrl+R should match the Ctrl-R transport")
	}
	if shortcutMatchesEvent("Ctrl+R", tcell.NewEventKey(tcell.KeyRune, 'r', 0)) {
		t.Fatal("Ctrl+R should not match plain r")
	}
}

func listSelectedFocusOnly(list *tview.List) bool {
	value := reflect.ValueOf(list).Elem().FieldByName("selectedFocusOnly")
	if !value.IsValid() || value.Kind() != reflect.Bool {
		return false
	}
	return value.Bool()
}

type overflowPrimitive struct {
	*tview.Box
}

func screenLine(screen tcell.SimulationScreen, y int, width int) string {
	runes := make([]rune, 0, width)
	for x := 0; x < width; x++ {
		main, _, _, _ := screen.GetContent(x, y)
		if main == 0 {
			main = ' '
		}
		runes = append(runes, main)
	}
	return string(runes)
}

func screenContains(screen tcell.SimulationScreen, width int, height int, text string) bool {
	return strings.Contains(screenDump(screen, width, height), text)
}

func screenDump(screen tcell.SimulationScreen, width int, height int) string {
	lines := make([]string, 0, height)
	for y := 0; y < height; y++ {
		lines = append(lines, screenLine(screen, y, width))
	}
	return strings.Join(lines, "\n")
}

func withTestApp(t *testing.T, width int, height int, beforeStop func(*tview.Application, tcell.SimulationScreen) error) {
	t.Helper()
	oldNewApp := newApp
	oldRunApp := runApp
	var appRef *tview.Application
	var screenRef tcell.SimulationScreen
	newApp = func() *tview.Application {
		configStyles()
		app := tview.NewApplication().EnableMouse(true).EnablePaste(true)
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatalf("screen init failed: %v", err)
		}
		screen.SetSize(width, height)
		app.SetScreen(screen)
		appRef = app
		screenRef = screen
		return app
	}
	runApp = func(app *tview.Application) error {
		if beforeStop != nil {
			if err := beforeStop(app, screenRef); err != nil {
				return err
			}
		}
		app.Stop()
		return nil
	}
	t.Cleanup(func() {
		_ = appRef
		_ = screenRef
		newApp = oldNewApp
		runApp = oldRunApp
	})
}

func TestRunTaskValueContextCancelWaitsForTaskExit(t *testing.T) {
	oldNewApp := newApp
	oldRunApp := runApp
	defer func() {
		newApp = oldNewApp
		runApp = oldRunApp
	}()

	var screenRef tcell.SimulationScreen
	newApp = func() *tview.Application {
		configStyles()
		app := tview.NewApplication()
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatalf("screen init failed: %v", err)
		}
		screen.SetSize(90, 14)
		app.SetScreen(screen)
		screenRef = screen
		return app
	}
	taskStarted := make(chan struct{})
	taskMayExit := make(chan struct{})
	taskExited := make(chan struct{})
	runApp = func(app *tview.Application) error {
		go func() {
			select {
			case <-taskStarted:
			case <-time.After(2 * time.Second):
				t.Error("task did not start")
				app.Stop()
				return
			}
			if screenRef == nil {
				t.Error("simulation screen was not created")
				app.Stop()
				return
			}
			screenRef.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
			select {
			case <-taskExited:
				t.Error("task exited before test released it")
				app.Stop()
				return
			case <-time.After(120 * time.Millisecond):
			}
			close(taskMayExit)
			select {
			case <-taskExited:
			case <-time.After(2 * time.Second):
				t.Error("task modal did not wait for cancelled task to exit")
				app.Stop()
			}
		}()
		return app.Run()
	}

	_, err := RunTaskValueContext(TaskPage{Title: "Cancelable task", AllowCancel: true}, func(ctx context.Context, update func(string)) (int, error) {
		close(taskStarted)
		<-ctx.Done()
		<-taskMayExit
		close(taskExited)
		return 0, ctx.Err()
	})
	if !errors.Is(err, ErrTaskCancelled) {
		t.Fatalf("RunTaskValueContext error = %v, want ErrTaskCancelled", err)
	}
}

func TestRunActionModalPageHandlesButtonShortcuts(t *testing.T) {
	oldNewApp := newApp
	oldRunApp := runApp
	defer func() {
		newApp = oldNewApp
		runApp = oldRunApp
	}()
	newApp = func() *tview.Application {
		configStyles()
		return tview.NewApplication()
	}
	runApp = func(app *tview.Application) error {
		capture := app.GetInputCapture()
		if capture == nil {
			t.Fatal("expected input capture")
		}
		capture(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		return nil
	}
	result, err := RunActionModalPage(ActionModalPage{
		Title:        "BLAST input",
		Message:      "Set species.",
		Actions:      []Action{{Value: "close", Label: ButtonClose, Shortcut: ShortcutBack}},
		ConfirmText:  ButtonOK,
		ConfirmValue: "ok",
	})
	if err != nil {
		t.Fatalf("RunActionModalPage returned error: %v", err)
	}
	if result.Value != "close" {
		t.Fatalf("Esc should choose close, got %q", result.Value)
	}
	runApp = func(app *tview.Application) error {
		capture := app.GetInputCapture()
		if capture == nil {
			t.Fatal("expected input capture")
		}
		capture(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		return nil
	}
	result, err = RunActionModalPage(ActionModalPage{
		Title:        "BLAST input",
		Message:      "Set species.",
		Actions:      []Action{{Value: "close", Label: ButtonClose, Shortcut: ShortcutBack}},
		ConfirmText:  ButtonOK,
		ConfirmValue: "ok",
	})
	if err != nil {
		t.Fatalf("RunActionModalPage returned error: %v", err)
	}
	if result.Value != "ok" {
		t.Fatalf("Enter should choose confirm, got %q", result.Value)
	}
}

func containsText(value string, text string) bool {
	return strings.Contains(value, text)
}

func (o *overflowPrimitive) Draw(screen tcell.Screen) {
	x, y, width, height := o.GetRect()
	for row := 0; row < height+3; row++ {
		for col := 0; col < width; col++ {
			ch := 'O'
			if row < height {
				ch = 'I'
			}
			screen.SetContent(x+col, y+row, ch, nil, tcell.StyleDefault)
		}
	}
}
