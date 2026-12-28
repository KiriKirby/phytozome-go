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
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KiriKirby/phytozome-go/internal/appfs"
	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/motif"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var ErrTaskCancelled = errors.New("task cancelled")

const (
	canvasTreePanelWidth       = 50
	canvasTreeMinimumLeftWidth = 72
	canvasTreeTargetProtein    = "protein"
	canvasTreeTargetDNA        = "dna"
	renameDialogWidth          = 58
	renameDialogHeight         = 8
	renameDialogFieldWidth     = 44
)

type NavAction string

const (
	NavNone            NavAction = ""
	NavBack            NavAction = "back"
	NavHome            NavAction = "home"
	NavExit            NavAction = "exit"
	NavRefresh         NavAction = "refresh"
	NavCustomizeGroups NavAction = "customize_groups"
)

type Choice struct {
	Value       string
	Label       string
	Description string
}

type ChoicePage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Description string
	Choices     []Choice
	AllowBack   bool
	AllowHome   bool
	ConfirmText string
	Hints       []string
}

type ChoiceGroup struct {
	Label       string
	Description string
	Choices     []Choice
}

type GroupedChoicePage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Description string
	Groups      []ChoiceGroup
	Initial     string
	AllowBack   bool
	AllowHome   bool
	ConfirmText string
	Hints       []string
}

type ChoiceResult struct {
	Value string
	Nav   NavAction
}

type TextInputPage struct {
	Breadcrumb    string
	Path          []string
	Title         string
	Description   string
	Label         string
	Initial       string
	Placeholder   string
	AllowEmpty    bool
	SkipWhenEmpty bool
	RawInput      bool
	AllowBack     bool
	AllowHome     bool
	ConfirmText   string
	Hints         []string
}

type TextInputResult struct {
	Text string
	Nav  NavAction
}

type MultiLinePage struct {
	Breadcrumb         string
	Path               []string
	Title              string
	Description        string
	Initial            string
	AllowEmpty         bool
	SkipWhenEmpty      bool
	RawInput           bool
	ConfirmOnEnter     bool
	AllowBack          bool
	AllowHome          bool
	ConfirmText        string
	EmptyText          string
	EmptyAction        string
	SecondaryText      string
	SecondaryShortcut  string
	SecondaryAction    string
	SkipText           string
	SkipShortcut       string
	AllowOpenFile      bool
	AllowOpenFiles     bool
	OpenFileTitle      string
	OpenFileDefaultDir string
	Hints              []string
}

type MultiLineResult struct {
	Text        string
	Nav         NavAction
	Action      string
	SourcePath  string
	SourcePaths []string
}

type TableColumn struct {
	ID         string
	Header     string
	Width      int
	Sortable   bool
	Reference  string
	Help       string
	MotifTotal int
}

type TableRow struct {
	Cells         []string
	CellColors    []tcell.Color
	Group         string
	Detail        string
	DetailPages   []DetailPage
	FilterFlag    bool
	FilterReason  string
	Selectable    bool
	SelectableSet bool
}

type DetailPage struct {
	Title string
	Items []DetailItem
}

type DetailItem struct {
	Label       string
	Value       string
	ActionLabel string
	ActionHint  string
	ActionKey   string
	AutoLoad    bool
	Loading     bool
}

type SortDirection int

const (
	SortAscending SortDirection = iota
	SortDescending
)

const (
	rowSelectionHeaderRow         = 0
	rowSelectionDividerRow        = 1
	rowSelectionFirstDataRow      = 2
	rowSelectionFirstDataColumn   = 2
	rowSelectionDetailModalHeight = 34
)

type rowSelectionLayout struct {
	headerRows    int
	dividerRow    int
	firstDataRow  int
	headerTwoLine bool
}

func newRowSelectionLayout(columns []TableColumn) rowSelectionLayout {
	layout := rowSelectionLayout{
		headerRows:   1,
		dividerRow:   rowSelectionDividerRow,
		firstDataRow: rowSelectionFirstDataRow,
	}
	for _, column := range columns {
		header := tableHeaderText(firstNonEmptyText(column.Header, column.ID))
		if strings.Contains(header, "\n") {
			layout.headerRows = 2
			layout.dividerRow = 2
			layout.firstDataRow = 3
			layout.headerTwoLine = true
			return layout
		}
	}
	return layout
}

type TableSort struct {
	Column    int
	Direction SortDirection
}

type RowSelectionPage struct {
	Breadcrumb    string
	Path          []string
	Title         string
	Description   string
	Columns       []TableColumn
	Rows          []TableRow
	Selected      []bool
	FilterFlags   []bool
	Sort          TableSort
	GroupSort     bool
	GroupLabels   []string
	AllowFilter   bool
	FilterText    string
	AllowDoneAll  bool
	AllowBack     bool
	AllowHome     bool
	ConfirmText   string
	GenerateText  string
	ExtraText     string
	ExtraShortcut string
	ExtraAction   string
	ExtraActions  []Action
	DetailAction  string
	Hints         []string
	State         RowSelectionState
	LoadDetail    func(ctx context.Context, rowIndex int, pageIndex int, itemIndex int) (DetailItem, bool, error)
	AliasColumnID string
	LoadAliases   func(rowIndex int) RowAliasChoices
	ApplyAlias    func(rowIndex int, alias string) (TableRow, error)
	ApplyCellEdit func(rowIndex int, columnID string, value string) (TableRow, error)
}

// UniversalFilterPage is the stable entry point for the replacement filter.
// Its body is intentionally empty until the new filter contract is designed.
type UniversalFilterPage struct {
	Breadcrumb string
	Path       []string
	Title      string
}

func RunUniversalFilterModal(page UniversalFilterPage) error {
	app := newApp()
	box := tview.NewBox().SetBorder(true).SetTitle(" New Universal Filter ").SetTitleAlign(tview.AlignCenter)
	root := pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), box)
	buttons := modalButtons([]buttonSpec{{Label: ButtonClose, Shortcut: ShortcutBack, Action: app.Stop, Visible: true}}, true, ButtonClose, ShortcutBack, func(NavAction) {}, app.Stop)
	wrap := newButtonFlex()
	wrap.AddItem(root, 0, 1, true)
	addButtonRow(wrap, buttons)
	app.SetRoot(wrap, true)
	app.SetFocus(box)
	return app.Run()
}

type RowAliasChoices struct {
	LabelName string
	Aliases   []string
}

type RowSelectionState struct {
	Valid          bool
	SelectedRow    int
	SelectedColumn int
	RowOffset      int
	ColumnOffset   int
	Sort           TableSort
	ControlHeaders bool
	HeaderColumn   int
}

type BlastRunItem struct {
	Label       string
	AltLabel    string
	Description string
	Columns     []TableColumn
	Rows        []TableRow
	RowNumbers  []int
	Selected    []bool
	FilterFlags []bool
	MSAFlags    []bool
}

type BlastRunSelectionPage struct {
	Breadcrumb                  string
	Path                        []string
	Title                       string
	Description                 string
	Items                       []BlastRunItem
	CanvasMode                  bool
	SidebarTitle                string
	EmptyTitle                  string
	EmptyMessage                string
	TableTitle                  string
	HideCopy                    bool
	ForceExportScope            bool
	DisableExportScope          bool
	DisableDoneAll              bool
	AllowFilter                 bool
	FilterText                  string
	AllowBack                   bool
	AllowHome                   bool
	ConfirmText                 string
	GenerateText                string
	ExtraText                   string
	ExtraShortcut               string
	ExtraAction                 string
	ExtraActions                []Action
	DetailAction                string
	Hints                       []string
	State                       BlastRunSelectionState
	LoadDetail                  func(ctx context.Context, runIndex int, rowIndex int, pageIndex int, itemIndex int) (DetailItem, bool, error)
	AliasColumnID               string
	LoadAliases                 func(runIndex int, rowIndex int) RowAliasChoices
	ApplyAlias                  func(runIndex int, rowIndex int, alias string) (TableRow, error)
	ApplyCellEdit               func(runIndex int, rowIndex int, columnID string, value string) (TableRow, error)
	ApplyTreeDisplayNameSource  func(sourceColumnID string) []BlastRunItem
	SetExternalSelectionUpdater func(func(selected [][]bool, msaFlags [][]bool))
	ExternalSelectionApplied    func(selected [][]bool, msaFlags [][]bool)
	SetExternalRefreshUpdater   func(func(refreshing bool, message string))
	TreePanelChanged            func(state CanvasTreePanelState, opened bool)
	TreePanel                   CanvasTreePanel
}

type BlastRunTableState struct {
	Valid          bool
	SelectedRow    int
	SelectedColumn int
	RowOffset      int
	ColumnOffset   int
}

type BlastRunSelectionState struct {
	Valid        bool
	CurrentRun   int
	ControlMode  int
	ListOffset   int
	Sort         TableSort
	HeaderColumn int
	Tables       []BlastRunTableState
}

type BlastRunSelectionResult struct {
	RunIndex         int
	ActionRow        int
	Selected         []bool
	SelectedByRun    [][]bool
	FilterFlagsByRun [][]bool
	MSAFlagsByRun    [][]bool
	FilterRequested  bool
	GenerateFile     bool
	Action           string
	DoneAll          bool
	Nav              NavAction
	State            BlastRunSelectionState
	TreePanel        CanvasTreePanelState
}

type CanvasTreePanel struct {
	Available           bool
	PreviewAvailable    bool
	State               CanvasTreePanelState
	InferencePrograms   []Choice
	DisplayNameSources  []Choice
	AlignmentMethods    []CanvasTreeMethod
	TreeMethods         []CanvasTreeMethod
	AlignmentByTarget   map[string][]CanvasTreeMethod
	TreeByTarget        map[string][]CanvasTreeMethod
	TreeByProgramTarget map[string]map[string][]CanvasTreeMethod
	TreeDefaultParams   map[string]map[string]string
	ExtraTreePages      []CanvasTreeSettingsPage
	Status              string
	OnOpen              func(CanvasTreePanelState)
	OnApply             func(CanvasTreePanelState)
}

type CanvasTreePanelState struct {
	Expanded               bool
	Focused                bool
	EnabledEver            bool
	CurrentControl         int
	ScrollOffset           int
	InferenceProgram       string
	DisplayNameSource      string
	ConversionTarget       string
	ConversionSkipUnselect bool
	AlignmentMethod        string
	AlignmentParams        map[string]string
	TreeMethod             string
	TreeParams             map[string]string
}

type CanvasTreeSettingsPage struct {
	ID         string
	Title      string
	Parameters []CanvasTreeParameter
}

type CanvasTreeMethod struct {
	ID         string
	Label      string
	Parameters []CanvasTreeParameter
}

type CanvasTreeParameter struct {
	ID        string
	Label     string
	Kind      string
	Value     string
	Default   string
	Options   []string
	ReadOnly  bool
	Section   bool
	Min       string
	Max       string
	Increment string
	Precision int
}

func blastRunSelectionShowsExportScope(page BlastRunSelectionPage) bool {
	if page.DisableExportScope {
		return false
	}
	return len(page.Items) > 1 || page.ForceExportScope
}

type CanvasPage struct {
	Breadcrumb                  string
	Path                        []string
	Title                       string
	Description                 string
	Items                       []BlastRunItem
	CurrentItem                 int
	NextNumericID               int
	AllowBack                   bool
	AllowHome                   bool
	ConfirmText                 string
	GenerateText                string
	ExtraActions                []Action
	State                       BlastRunSelectionState
	AliasColumnID               string
	LoadAliases                 func(runIndex int, rowIndex int) RowAliasChoices
	ApplyAlias                  func(runIndex int, rowIndex int, alias string) (TableRow, error)
	ApplyCellEdit               func(runIndex int, rowIndex int, columnID string, value string) (TableRow, error)
	ApplyTreeDisplayNameSource  func(sourceColumnID string) []BlastRunItem
	SetExternalSelectionUpdater func(func(selected [][]bool, msaFlags [][]bool))
	ExternalSelectionApplied    func(selected [][]bool, msaFlags [][]bool)
	SetExternalRefreshUpdater   func(func(refreshing bool, message string))
	LoadDetail                  func(ctx context.Context, runIndex int, rowIndex int, pageIndex int, itemIndex int) (DetailItem, bool, error)
	TreePanel                   CanvasTreePanel
	TreePanelChanged            func(state CanvasTreePanelState, opened bool)
}

type CanvasResult struct {
	Items         []model.CanvasItem
	CurrentItem   int
	NextNumericID int
	GenerateFile  bool
	DoneAll       bool
	Action        string
	ActionRow     int
	Nav           NavAction
	State         BlastRunSelectionState
	RunIndex      int
	SelectedByRun [][]bool
	MSAFlagsByRun [][]bool
	TreePanel     CanvasTreePanelState
}

func RunCanvasPage(page CanvasPage) (CanvasResult, error) {
	items := append([]BlastRunItem(nil), page.Items...)
	if len(items) == 0 {
		app := newApp()
		var result CanvasResult
		body := newButtonFlex()
		if strings.TrimSpace(page.Description) != "" {
			body.AddItem(textBlock(page.Description), 2, 0, false)
		}
		sidebar := newBlastRunSidebar()
		sidebar.SetTitle(" Canvas list ")
		sidebar.SetTitleAlign(tview.AlignCenter)
		sidebar.SetItems(nil)
		sidebar.SetCurrentItem(0)
		empty := textPanel(firstNonEmptyText(page.Title, "Canvas"), "Canvas is empty. Add a canvas to start building this workspace.")
		empty.SetBorder(true)
		empty.SetTitle(" Canvas ")
		empty.SetTitleAlign(tview.AlignCenter)
		content := tview.NewFlex().SetDirection(tview.FlexColumn)
		content.AddItem(sidebar, maxInt(len([]rune(" Canvas list ")), 18), 0, false)
		content.AddItem(empty, 0, 1, true)
		body.AddItem(content, 0, 1, true)
		actions := []buttonSpec{
			{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; app.Stop() }, Visible: page.AllowBack},
			{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { result.Nav = NavHome; app.Stop() }, Visible: page.AllowHome},
			{Value: "add_item", Label: "Add canvas", Shortcut: "Ctrl+D", Action: func() { result.Action = "add_item"; app.Stop() }, Visible: true, LeftPrimary: true},
			{Label: conciseActionLabel(page.GenerateText, ButtonSave), Shortcut: ShortcutExport, Action: func() { result.GenerateFile = true; app.Stop() }, Visible: true, Primary: true},
		}
		addButtonRow(body, buttonRow(actions...))
		addHints(body, []string{"Canvas list stays visible in all states. Ctrl+D adds a canvas and opens the full-screen input view. Save snapshot writes the whole canvas workspace."})
		root := pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
		setPageRoot(app, root)
		app.SetFocus(body)
		installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				if page.AllowBack {
					result.Nav = NavBack
					app.Stop()
				}
				return nil
			case tcell.KeyCtrlO:
				if page.AllowHome {
					result.Nav = NavHome
					app.Stop()
				}
				return nil
			}
			if shortcutMatchesEvent("Ctrl+D", event) {
				result.Action = "add_item"
				app.Stop()
				return nil
			}
			if shortcutMatchesEvent(ShortcutExport, event) {
				result.GenerateFile = true
				app.Stop()
				return nil
			}
			return event
		})
		if err := runApp(app); err != nil {
			return CanvasResult{}, err
		}
		return result, nil
	}
	blastResult, err := RunBlastRunSelectionPage(BlastRunSelectionPage{
		Breadcrumb:                  page.Breadcrumb,
		Path:                        page.Path,
		Title:                       page.Title,
		Description:                 page.Description,
		Items:                       items,
		CanvasMode:                  true,
		SidebarTitle:                "Canvas list",
		EmptyTitle:                  "Canvas",
		EmptyMessage:                "Canvas is empty. Add a canvas item to start building this workspace.",
		TableTitle:                  "Canvas",
		HideCopy:                    true,
		DisableExportScope:          true,
		DisableDoneAll:              true,
		AllowBack:                   page.AllowBack,
		AllowHome:                   page.AllowHome,
		ConfirmText:                 page.ConfirmText,
		GenerateText:                page.GenerateText,
		ExtraActions:                page.ExtraActions,
		State:                       page.State,
		AliasColumnID:               page.AliasColumnID,
		LoadAliases:                 page.LoadAliases,
		ApplyAlias:                  page.ApplyAlias,
		ApplyCellEdit:               page.ApplyCellEdit,
		ApplyTreeDisplayNameSource:  page.ApplyTreeDisplayNameSource,
		SetExternalSelectionUpdater: page.SetExternalSelectionUpdater,
		ExternalSelectionApplied:    page.ExternalSelectionApplied,
		SetExternalRefreshUpdater:   page.SetExternalRefreshUpdater,
		LoadDetail:                  page.LoadDetail,
		TreePanel:                   page.TreePanel,
		TreePanelChanged:            page.TreePanelChanged,
	})
	if err != nil {
		return CanvasResult{}, err
	}
	return CanvasResult{
		CurrentItem:   blastResult.RunIndex,
		GenerateFile:  blastResult.GenerateFile,
		DoneAll:       blastResult.DoneAll,
		Action:        blastResult.Action,
		ActionRow:     blastResult.ActionRow,
		Nav:           blastResult.Nav,
		State:         blastResult.State,
		NextNumericID: page.NextNumericID,
		RunIndex:      blastResult.RunIndex,
		SelectedByRun: blastResult.SelectedByRun,
		MSAFlagsByRun: blastResult.MSAFlagsByRun,
		TreePanel:     blastResult.TreePanel,
	}, nil
}

type buttonRowPrimitive struct {
	*tview.Box
	buttons  []buttonSpec
	selected int
}

type buttonFlex struct {
	*tview.Flex
	rows            []*buttonRowPrimitive
	lastLayoutWidth int
}

type localizedHelpPage struct {
	Label    string
	Shortcut string
	Title    string
	Text     string
}

type localizedHelpModal struct {
	pages       []localizedHelpPage
	helpBody    *buttonFlex
	helpTitle   *tview.TextView
	helpText    *tview.TextView
	helpButtons *buttonRowPrimitive
	index       int
}

type detailTabBarPrimitive struct {
	*tview.Box
	titles   []string
	current  int
	onSelect func(index int)
}

type detailTabPosition struct {
	index int
	left  int
	right int
}

type detailListPrimitive struct {
	*tview.Box
	items   []DetailItem
	current int
	offset  int
	follow  bool
	changed func(index int)
}

type detailRenderedLine struct {
	itemIndex int
	text      string
	label     bool
}

type detailOverlay struct {
	body    *buttonFlex
	tabs    *detailTabBarPrimitive
	list    *detailListPrimitive
	buttons *buttonRowPrimitive
	pages   []DetailPage
	current int
	load    func(ctx context.Context, pageIndex int, itemIndex int) (DetailItem, bool, error)
	extra   func(pageIndex int, itemIndex int)
	app     *tview.Application
	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	closed  atomic.Bool
}

type clippedPrimitive struct {
	*tview.Box
	child tview.Primitive
}

type focusProxyPrimitive struct {
	*tview.Box
	child       tview.Primitive
	focusTarget func() tview.Primitive
}

type clippingScreen struct {
	tcell.Screen
	x      int
	y      int
	width  int
	height int
}

type pageSelectorPrimitive struct {
	*tview.Box
	totalPages  int
	currentPage int
	matches     int
	summary     string
	onSelect    func(page int)
}

type blastRunSidebarItem struct {
	Primary   string
	Secondary []string
	Lines     string
}

type blastRunSidebar struct {
	*tview.Box
	items   []blastRunSidebarItem
	current int
	offset  int
	changed func(index int)
}

type pasteStatus struct {
	view  *tview.TextView
	seq   atomic.Uint64
	busy  atomic.Bool
	focus func()
}

var pasteClipboardText = readClipboardText

var (
	selectInputFile  = appfs.SelectFile
	selectInputFiles = appfs.SelectFiles
)

type rowSelectionTable struct {
	*tview.Table
	dividerRow   int
	columnWidths []int
}

type checkboxModule struct {
	*tview.Box
	label   string
	checked func() bool
	toggle  func()
	enabled func() bool
}

type actionButtonModule struct {
	*tview.Box
	label  string
	action func()
}

type canvasTreePanelField struct {
	primitive tview.Primitive
	input     *tview.InputField
	group     int
}

type canvasTreePanelPrimitive struct {
	*tview.Box
	panel            CanvasTreePanel
	app              *tview.Application
	onApply          func(state CanvasTreePanelState)
	onFocus          func()
	onRefresh        func()
	editText         func(title string, initial string, commit func(string))
	pageSelector     *pageSelectorPrimitive
	root             *tview.Flex
	pageContainer    *tview.Pages
	pageBodies       []*buttonFlex
	fieldsByPage     [][]canvasTreePanelField
	focusIndexByPage []int
}

func newCanvasTreePanelPrimitive(panel CanvasTreePanel, app *tview.Application, onApply func(CanvasTreePanelState), onFocus func(), onRefresh func(), editText func(string, string, func(string))) *canvasTreePanelPrimitive {
	box := tview.NewBox()
	box.SetBorder(true)
	box.SetTitle(" System tree tools ")
	box.SetTitleAlign(tview.AlignCenter)
	box.SetBorderColor(colorTreeBorder)
	box.SetTitleColor(colorTreeBorder)
	box.SetFocusFunc(func() {
		box.SetBorderColor(colorTreeAction)
		box.SetTitleColor(colorTreeAction)
	})
	box.SetBlurFunc(func() {
		box.SetBorderColor(colorTreeBorder)
		box.SetTitleColor(colorTreeBorder)
	})
	return &canvasTreePanelPrimitive{
		Box:       box,
		panel:     panel,
		app:       app,
		onApply:   onApply,
		onFocus:   onFocus,
		onRefresh: onRefresh,
		editText:  editText,
	}
}

func (c *canvasTreePanelPrimitive) currentState() CanvasTreePanelState {
	state := c.panel.State
	state = normalizeCanvasTreePanelConversionState(state)
	if state.AlignmentParams == nil {
		state.AlignmentParams = map[string]string{}
	}
	if state.TreeParams == nil {
		state.TreeParams = map[string]string{}
	}
	return state
}

func (c *canvasTreePanelPrimitive) applyState(state CanvasTreePanelState) {
	state.EnabledEver = true
	if state.CurrentControl < 0 {
		state.CurrentControl = 0
	}
	state = normalizeCanvasTreePanelConversionState(state)
	if state.AlignmentParams == nil {
		state.AlignmentParams = map[string]string{}
	}
	if state.TreeParams == nil {
		state.TreeParams = map[string]string{}
	}
	c.panel.State = state
	c.syncUIState()
	if c.onApply != nil {
		c.onApply(state)
	}
}

func normalizeCanvasTreePanelConversionState(state CanvasTreePanelState) CanvasTreePanelState {
	switch strings.ToLower(strings.TrimSpace(state.InferenceProgram)) {
	case "iqtree", "iq-tree", "iqtree3", "iq-tree3", "iqtree_3":
		state.InferenceProgram = "iqtree_3"
	default:
		state.InferenceProgram = "mega_phgo_12_1"
	}
	switch strings.ToLower(strings.TrimSpace(state.ConversionTarget)) {
	case canvasTreeTargetDNA, "nucleotide":
		state.ConversionTarget = canvasTreeTargetDNA
	default:
		state.ConversionTarget = canvasTreeTargetProtein
	}
	return state
}

func canvasTreeMethodIndex(methods []CanvasTreeMethod, id string) int {
	id = strings.TrimSpace(id)
	if id != "" {
		for i, method := range methods {
			if strings.EqualFold(strings.TrimSpace(method.ID), id) {
				return i
			}
		}
	}
	if len(methods) > 0 {
		return 0
	}
	return -1
}

func canvasTreePanelMethodAvailable(methods []CanvasTreeMethod, id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	for _, method := range methods {
		if strings.EqualFold(strings.TrimSpace(method.ID), id) {
			return true
		}
	}
	return false
}

func canvasTreeChoiceIndex(choices []Choice, value string) int {
	value = strings.TrimSpace(value)
	if value != "" {
		for i, choice := range choices {
			if strings.EqualFold(strings.TrimSpace(choice.Value), value) {
				return i
			}
		}
	}
	if len(choices) > 0 {
		return 0
	}
	return -1
}

func canvasTreeParamValue(params map[string]string, param CanvasTreeParameter) string {
	if params != nil {
		if value, ok := params[param.ID]; ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if strings.TrimSpace(param.Value) != "" {
		return strings.TrimSpace(param.Value)
	}
	return strings.TrimSpace(param.Default)
}

func canvasTreeSetDefaults(params map[string]string, method CanvasTreeMethod) {
	if params == nil {
		return
	}
	for key := range params {
		delete(params, key)
	}
	for _, param := range method.Parameters {
		if param.Section || param.ReadOnly || strings.TrimSpace(param.ID) == "" {
			continue
		}
		params[param.ID] = canvasTreeParamValue(params, param)
	}
}

func canvasTreeMethodDefaults(method CanvasTreeMethod) map[string]string {
	values := map[string]string{}
	canvasTreeSetDefaults(values, method)
	return values
}

func (c *canvasTreePanelPrimitive) Draw(screen tcell.Screen) {
	c.SetBorderColor(colorTreeBorder)
	c.SetTitleColor(colorTreeBorder)
	c.Box.DrawForSubclass(screen, c)
	x, y, width, height := c.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	if c.root == nil {
		c.rebuildUI()
	}
	c.root.SetRect(x, y, width, height)
	c.root.Draw(screen)
}

func canvasTreeLooksBooleanOptions(options []string) bool {
	return len(options) == 2
}

func canvasTreeCheckboxValue(options []string, checked bool) string {
	if len(options) != 2 {
		return ""
	}
	first := strings.TrimSpace(options[0])
	second := strings.TrimSpace(options[1])
	if checked {
		if canvasTreeOptionLooksOff(first) || canvasTreeOptionLooksFalse(first) {
			return second
		}
		return first
	}
	if canvasTreeOptionLooksOff(first) || canvasTreeOptionLooksFalse(first) {
		return first
	}
	return second
}

func canvasTreeCheckboxChecked(value string, options []string) bool {
	if len(options) != 2 {
		return false
	}
	value = strings.TrimSpace(value)
	if value == "" {
		value = strings.TrimSpace(options[0])
	}
	if canvasTreeOptionLooksOn(value) || canvasTreeOptionLooksTrue(value) {
		return true
	}
	if canvasTreeOptionLooksOff(value) || canvasTreeOptionLooksFalse(value) {
		return false
	}
	return strings.EqualFold(value, strings.TrimSpace(canvasTreeCheckboxValue(options, true)))
}

func canvasTreeOptionLooksOn(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "yes", "enabled", "enable", "true", "1":
		return true
	default:
		return false
	}
}

func canvasTreeOptionLooksOff(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off", "no", "none", "disabled", "disable", "false", "0":
		return true
	default:
		return false
	}
}

func canvasTreeOptionLooksTrue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes", "on", "enabled", "enable", "1":
		return true
	default:
		return false
	}
}

func canvasTreeOptionLooksFalse(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "false", "no", "off", "disabled", "disable", "0":
		return true
	default:
		return false
	}
}

func (c *canvasTreePanelPrimitive) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return c.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if c.root == nil {
			c.rebuildUI()
		}
		_ = c.handleKey(event)
	})
}

func (c *canvasTreePanelPrimitive) handleKey(event *tcell.EventKey) bool {
	if event == nil {
		return true
	}
	if c.root == nil {
		c.rebuildUI()
	}
	page := c.currentPage()
	current, dropDown, _ := c.currentField()
	switch event.Key() {
	case tcell.KeyPgUp:
		c.focusPage(page-1, true)
		return true
	case tcell.KeyPgDn:
		c.focusPage(page+1, true)
		return true
	case tcell.KeyTab:
		if dropDown != nil && dropDown.IsOpen() {
			deliverDropDownKey(dropDown, event, c.app)
			return true
		}
		c.focusPage(page+1, true)
		return true
	case tcell.KeyBacktab:
		if dropDown != nil && dropDown.IsOpen() {
			deliverDropDownKey(dropDown, event, c.app)
			return true
		}
		c.focusPage(page-1, true)
		return true
	case tcell.KeyUp:
		if dropDown != nil && dropDown.IsOpen() {
			deliverDropDownKey(dropDown, event, c.app)
			return true
		}
		c.focusWithinPage(page, -1)
		return true
	case tcell.KeyDown:
		if dropDown != nil && dropDown.IsOpen() {
			deliverDropDownKey(dropDown, event, c.app)
			return true
		}
		c.focusWithinPage(page, 1)
		return true
	case tcell.KeyEnter:
		if dropDown != nil && dropDown.IsOpen() {
			deliverDropDownKey(dropDown, event, c.app)
			return true
		}
		c.focusPage(page+1, false)
		return true
	case tcell.KeyRune:
		if dropDown != nil {
			if event.Rune() == ' ' {
				if dropDown.IsOpen() {
					deliverDropDownKey(dropDown, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), c.app)
				} else {
					deliverDropDownKey(dropDown, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), c.app)
				}
				return true
			}
			if dropDown.IsOpen() {
				deliverDropDownKey(dropDown, event, c.app)
				return true
			}
		}
		if event.Rune() == ' ' {
			if box, ok := current.(*checkboxModule); ok {
				box.toggleChecked()
				return true
			}
		}
	}
	if dropDown != nil && dropDown.IsOpen() {
		deliverDropDownKey(dropDown, event, c.app)
		return true
	}
	if input := c.currentInput(); input != nil && inputFieldEditKey(event) {
		deliverInputFieldKey(input, event, c.app)
		return true
	}
	return true
}

func (c *canvasTreePanelPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return c.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if c.root == nil {
			c.rebuildUI()
		}
		if event == nil || !c.InRect(event.Position()) {
			return false, nil
		}
		state := c.currentState()
		state.Focused = true
		c.applyState(state)
		if setFocus != nil {
			setFocus(c)
		}
		if c.onFocus != nil {
			c.onFocus()
		}
		if handler := c.root.MouseHandler(); handler != nil {
			consumed, primitive := handler(action, event, func(p tview.Primitive) {
				if setFocus != nil && p != nil {
					setFocus(p)
				}
			})
			if primitive != nil {
				c.captureCurrentControl()
			}
			if consumed {
				c.captureCurrentControl()
				state := c.currentState()
				if !state.Focused {
					state.Focused = true
					c.applyState(state)
				}
				if c.onFocus != nil {
					c.onFocus()
				}
			}
			return consumed, primitive
		}
		return true, c
	})
}

func (c *canvasTreePanelPrimitive) currentField() (tview.Primitive, *tview.DropDown, int) {
	page := c.currentPage()
	if page < 0 || page >= len(c.fieldsByPage) {
		return nil, nil, -1
	}
	fields := c.fieldsByPage[page]
	if len(fields) == 0 {
		return nil, nil, -1
	}
	index := c.focusIndexByPage[page]
	if index < 0 || index >= len(fields) {
		index = 0
	}
	primitive := fields[index].primitive
	if dropDown, ok := primitive.(*tview.DropDown); ok {
		return primitive, dropDown, index
	}
	return primitive, nil, index
}

func (c *canvasTreePanelPrimitive) currentInput() *tview.InputField {
	page := c.currentPage()
	if page < 0 || page >= len(c.fieldsByPage) {
		return nil
	}
	fields := c.fieldsByPage[page]
	if len(fields) == 0 {
		return nil
	}
	index := c.focusIndexByPage[page]
	if index < 0 || index >= len(fields) {
		index = 0
	}
	return fields[index].input
}

func (c *canvasTreePanelPrimitive) currentPage() int {
	state := c.currentState()
	last := maxInt(0, len(c.fieldsByPage)-1)
	return maxInt(0, minInt(state.CurrentControl, last))
}

func (c *canvasTreePanelPrimitive) focusWithinPage(page int, delta int) {
	if page < 0 || page >= len(c.fieldsByPage) {
		return
	}
	fields := c.fieldsByPage[page]
	if len(fields) == 0 {
		return
	}
	index := c.focusIndexByPage[page] + delta
	if index < 0 || index >= len(fields) {
		return
	}
	c.focusIndexByPage[page] = index
	if c.pageSelector != nil {
		c.pageSelector.currentPage = page
	}
	c.focusField(page, index)
}

func (c *canvasTreePanelPrimitive) focusPage(page int, focusFirst bool) {
	if len(c.fieldsByPage) == 0 {
		return
	}
	if page < 0 {
		page = len(c.fieldsByPage) - 1
	}
	if page >= len(c.fieldsByPage) {
		if !focusFirst {
			if c.onRefresh != nil {
				c.onRefresh()
			}
			return
		}
		page = 0
	}
	if c.pageSelector != nil {
		c.pageSelector.currentPage = page
	}
	if c.pageContainer != nil {
		c.pageContainer.SwitchToPage(fmt.Sprintf("tree-page-%d", page))
		for i := range c.fieldsByPage {
			name := fmt.Sprintf("tree-page-%d", i)
			if i == page {
				c.pageContainer.ShowPage(name)
			} else {
				c.pageContainer.HidePage(name)
			}
		}
	}
	index := c.focusIndexByPage[page]
	if focusFirst {
		index = 0
		c.focusIndexByPage[page] = 0
	}
	c.focusField(page, index)
	state := c.currentState()
	state.CurrentControl = page
	c.applyState(state)
}

func (c *canvasTreePanelPrimitive) focusField(page int, index int) {
	if page < 0 || page >= len(c.fieldsByPage) {
		return
	}
	fields := c.fieldsByPage[page]
	if len(fields) == 0 {
		return
	}
	if index < 0 || index >= len(fields) {
		index = 0
	}
	c.focusIndexByPage[page] = index
	if c.app != nil {
		c.app.SetFocus(fields[index].primitive)
	}
	if c.onFocus != nil {
		c.onFocus()
	}
}

func (c *canvasTreePanelPrimitive) captureCurrentControl() {
	page := c.currentPage()
	for p, fields := range c.fieldsByPage {
		for i, field := range fields {
			if field.primitive != nil && field.primitive.HasFocus() {
				c.focusIndexByPage[p] = i
				page = p
				break
			}
		}
	}
	state := c.currentState()
	state.CurrentControl = page
	c.applyState(state)
}

func (c *canvasTreePanelPrimitive) Focus(delegate func(p tview.Primitive)) {
	if c.root == nil {
		c.rebuildUI()
	}
	page := c.currentPage()
	if page >= 0 && page < len(c.fieldsByPage) && len(c.fieldsByPage[page]) > 0 {
		index := c.focusIndexByPage[page]
		if index < 0 || index >= len(c.fieldsByPage[page]) {
			index = 0
		}
		delegate(c.fieldsByPage[page][index].primitive)
		return
	}
	c.Box.Focus(delegate)
}

func (c *canvasTreePanelPrimitive) HasFocus() bool {
	if c.root != nil && c.root.HasFocus() {
		return true
	}
	return c.Box.HasFocus()
}

func (c *canvasTreePanelPrimitive) Blur() {
	c.Box.Blur()
	if c.root != nil {
		c.root.Blur()
	}
}

func (c *canvasTreePanelPrimitive) rebuildUI() {
	state := c.currentState()
	totalPages := 3 + len(c.panel.ExtraTreePages)
	c.pageSelector = &pageSelectorPrimitive{Box: tview.NewBox(), totalPages: totalPages, currentPage: minInt(state.CurrentControl, totalPages-1)}
	c.pageSelector.onSelect = func(page int) {
		c.focusPage(page, true)
	}
	c.pageContainer = tview.NewPages()
	c.pageBodies = make([]*buttonFlex, 0, totalPages)
	c.fieldsByPage = make([][]canvasTreePanelField, totalPages)
	c.focusIndexByPage = make([]int, totalPages)

	convertPage, convertFields := c.buildConversionPage()
	alignPage, alignFields := c.buildAlignPage()
	treePage, treeFields := c.buildTreePage()
	c.pageBodies = append(c.pageBodies, convertPage, alignPage, treePage)
	c.fieldsByPage[0] = convertFields
	c.fieldsByPage[1] = alignFields
	c.fieldsByPage[2] = treeFields
	c.pageContainer.AddPage("tree-page-0", convertPage, true, state.CurrentControl == 0)
	c.pageContainer.AddPage("tree-page-1", alignPage, true, state.CurrentControl == 1)
	c.pageContainer.AddPage("tree-page-2", treePage, true, state.CurrentControl == 2)
	for i, definition := range c.panel.ExtraTreePages {
		pageIndex := i + 3
		page, fields := c.buildExtraTreePage(definition, pageIndex)
		c.pageBodies = append(c.pageBodies, page)
		c.fieldsByPage[pageIndex] = fields
		c.pageContainer.AddPage(fmt.Sprintf("tree-page-%d", pageIndex), page, true, state.CurrentControl == pageIndex)
	}

	c.root = tview.NewFlex().SetDirection(tview.FlexRow)
	c.root.AddItem(c.pageSelector, 3, 0, false)
	c.root.AddItem(c.pageContainer, 0, 1, true)
	c.syncUIState()
}

func (c *canvasTreePanelPrimitive) syncUIState() {
	if c.root == nil {
		return
	}
	state := c.currentState()
	page := maxInt(0, minInt(state.CurrentControl, len(c.fieldsByPage)-1))
	if c.pageSelector != nil {
		c.pageSelector.currentPage = page
		summaries := []string{"Mode settings", "Align settings", "Tree settings"}
		for _, extra := range c.panel.ExtraTreePages {
			summaries = append(summaries, extra.Title)
		}
		c.pageSelector.summary = summaries[page]
	}
	if c.pageContainer != nil {
		c.pageContainer.SwitchToPage(fmt.Sprintf("tree-page-%d", page))
		c.pageContainer.ShowPage(fmt.Sprintf("tree-page-%d", page))
		for i := 0; i < len(c.fieldsByPage); i++ {
			if i == page {
				continue
			}
			c.pageContainer.HidePage(fmt.Sprintf("tree-page-%d", i))
		}
	}
}

func (c *canvasTreePanelPrimitive) buildAlignPage() (*buttonFlex, []canvasTreePanelField) {
	state := c.currentState()
	body := newButtonFlex()
	module := newButtonFlex()
	module.SetBorder(true)
	module.SetTitle(" Align settings ")
	module.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(module.Box, true)
	attachFocusBorder(module.Box)
	module.AddItem(textBlock("Choose the alignment method first. The parameter area below updates to match the selected align type and uses the same control rules as the program's other parameter windows."), 3, 0, false)
	methodDropDown := c.newChoiceDropDown("Align type", c.panel.AlignmentMethods, state.AlignmentMethod, func(id string) {
		next := c.currentState()
		next.AlignmentMethod = id
		if i := canvasTreeMethodIndex(c.panel.AlignmentMethods, id); i >= 0 {
			next.AlignmentParams = canvasTreeMethodDefaults(c.panel.AlignmentMethods[i])
		}
		next.CurrentControl = 1
		c.panel.State = next
		c.rebuildUI()
		c.applyState(next)
	})
	module.AddItem(methodDropDown, 1, 0, true)
	fields := []canvasTreePanelField{{primitive: methodDropDown, group: 0}}
	methodIndex := canvasTreeMethodIndex(c.panel.AlignmentMethods, state.AlignmentMethod)
	if methodIndex >= 0 {
		currentSection := ""
		for _, param := range c.panel.AlignmentMethods[methodIndex].Parameters {
			if param.Section {
				currentSection = firstNonEmptyText(param.Label, currentSection)
				module.AddItem(sectionHeader(currentSection), 1, 0, false)
				continue
			}
			if !canvasTreeParamVisible(param, state.AlignmentParams) {
				continue
			}
			if param.ReadOnly {
				text := canvasTreeReadOnlyParamText(param, state.AlignmentParams)
				module.AddItem(textBlock(text), maxInt(1, len(splitSidebarLines(text))), 0, false)
				continue
			}
			primitive, field, height := c.controlForParam(param, state.AlignmentParams, func(value string) {
				next := c.currentState()
				if next.AlignmentParams == nil {
					next.AlignmentParams = map[string]string{}
				}
				next.AlignmentParams[param.ID] = value
				if canvasTreeParamMayAffectVisibility(param.ID) {
					c.panel.State = next
					c.rebuildUI()
				}
				c.applyState(next)
			})
			module.AddItem(primitive, height, 0, false)
			fields = append(fields, field)
		}
	}
	body.AddItem(module, 0, 1, true)
	return body, fields
}

func (c *canvasTreePanelPrimitive) buildConversionPage() (*buttonFlex, []canvasTreePanelField) {
	body := newButtonFlex()
	module := newButtonFlex()
	module.SetBorder(true)
	module.SetTitle(" Sequence mode ")
	module.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(module.Box, true)
	attachFocusBorder(module.Box)
	module.AddItem(textBlock("Choose which MEGA alignment surface this run uses. PHgo does not pre-convert, validate, repair, or filter biological sequences; MEGA runtime handles the computation and reports any failures."), 4, 0, false)
	fields := make([]canvasTreePanelField, 0, 4)

	module.AddItem(sectionHeader("Tree inference program"), 1, 0, false)
	programDropDown := c.newValueDropDown("Program", c.panel.InferencePrograms, c.currentState().InferenceProgram, func(value string) {
		next := c.currentState()
		next.InferenceProgram = value
		next.CurrentControl = 0
		c.applyInferenceProgram(&next)
		c.panel.State = next
		c.rebuildUI()
		c.applyState(next)
	})
	module.AddItem(programDropDown, 1, 0, true)
	fields = append(fields, canvasTreePanelField{primitive: programDropDown, group: 0})

	module.AddItem(sectionHeader("MEGA sequence mode"), 1, 0, false)
	for _, option := range []struct {
		value string
		label string
	}{
		{canvasTreeTargetProtein, "Protein mode"},
		{canvasTreeTargetDNA, "DNA mode"},
	} {
		value := option.value
		box := newCheckboxModule(option.label, func() bool {
			return strings.EqualFold(c.currentState().ConversionTarget, value)
		}, func() {
			next := c.currentState()
			next.ConversionTarget = value
			next.CurrentControl = 0
			c.applyConversionTarget(&next)
			c.panel.State = next
			c.rebuildUI()
			c.applyState(next)
		})
		module.AddItem(box, 1, 0, false)
		fields = append(fields, canvasTreePanelField{primitive: box, group: 0})
	}

	module.AddItem(sectionHeader("Runtime-reported skipped rows"), 1, 0, false)
	skipBox := newCheckboxModule("If MEGA reports skipped rows, also unselect them when continuing", func() bool {
		return c.currentState().ConversionSkipUnselect
	}, func() {
		next := c.currentState()
		next.ConversionSkipUnselect = !next.ConversionSkipUnselect
		next.CurrentControl = 0
		c.applyState(next)
	})
	module.AddItem(skipBox, 2, 0, false)
	fields = append(fields, canvasTreePanelField{primitive: skipBox, group: 0})

	alignHelp := strings.Join([]string{
		"Align modes:",
		"Protein: ClustalW/MUSCLE = amino-acid alignment.",
		"DNA: ClustalW (DNA)/MUSCLE (DNA) = base alignment.",
		"DNA: ClustalW (Codons)/MUSCLE (Codons) = CDS codon alignment.",
	}, "\n")
	module.AddItem(sectionHeader("Mode guide"), 1, 0, false)
	module.AddItem(textBlock(alignHelp), maxInt(4, len(splitSidebarLines(alignHelp))), 0, false)

	body.AddItem(module, 0, 1, true)
	return body, fields
}

func (c *canvasTreePanelPrimitive) applyConversionTarget(state *CanvasTreePanelState) {
	if c == nil || state == nil {
		return
	}
	target := normalizeCanvasTreePanelConversionState(*state).ConversionTarget
	state.ConversionTarget = target
	if methods := c.panel.AlignmentByTarget[target]; len(methods) > 0 {
		c.panel.AlignmentMethods = methods
		if !canvasTreePanelMethodAvailable(methods, state.AlignmentMethod) {
			state.AlignmentMethod = strings.TrimSpace(methods[0].ID)
		}
		if i := canvasTreeMethodIndex(methods, state.AlignmentMethod); i >= 0 {
			state.AlignmentParams = canvasTreeMethodDefaults(methods[i])
		}
	}
	treeMethods := c.panel.TreeByTarget[target]
	if byTarget := c.panel.TreeByProgramTarget[state.InferenceProgram]; byTarget != nil {
		treeMethods = byTarget[target]
	}
	if methods := treeMethods; len(methods) > 0 {
		c.panel.TreeMethods = methods
		if !canvasTreePanelMethodAvailable(methods, state.TreeMethod) {
			state.TreeMethod = strings.TrimSpace(methods[0].ID)
		}
		if i := canvasTreeMethodIndex(methods, state.TreeMethod); i >= 0 {
			state.TreeParams = canvasTreeMethodDefaults(methods[i])
		}
	}
}

func (c *canvasTreePanelPrimitive) applyInferenceProgram(state *CanvasTreePanelState) {
	if c == nil || state == nil {
		return
	}
	*state = normalizeCanvasTreePanelConversionState(*state)
	target := state.ConversionTarget
	if byTarget := c.panel.TreeByProgramTarget[state.InferenceProgram]; byTarget != nil {
		if methods := byTarget[target]; len(methods) > 0 {
			c.panel.TreeMethods = methods
			state.TreeMethod = strings.TrimSpace(methods[0].ID)
			if defaults := c.panel.TreeDefaultParams[state.TreeMethod]; defaults != nil {
				state.TreeParams = cloneStringMapTUI(defaults)
			} else {
				state.TreeParams = canvasTreeMethodDefaults(methods[0])
			}
		}
	}
}

func (c *canvasTreePanelPrimitive) buildTreePage() (*buttonFlex, []canvasTreePanelField) {
	state := c.currentState()
	body := newButtonFlex()
	module := newButtonFlex()
	module.SetBorder(true)
	module.SetTitle(" Tree settings ")
	module.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(module.Box, true)
	attachFocusBorder(module.Box)
	module.AddItem(textBlock("Tree settings combines label display and tree inference controls. Only the options needed inside the terminal stay here; web-only viewer controls remain in the browser viewer."), 3, 0, false)
	displayDropDown := c.newDisplayNameDropDown(state.DisplayNameSource, func(value string) {
		next := c.currentState()
		next.DisplayNameSource = value
		c.applyState(next)
	})
	module.AddItem(displayDropDown, 1, 0, true)
	fields := []canvasTreePanelField{{primitive: displayDropDown, group: 0}}
	module.AddItem(sectionHeader("Inference"), 1, 0, false)
	treeMethodDropDown := c.newChoiceDropDown("Tree method", c.panel.TreeMethods, state.TreeMethod, func(id string) {
		next := c.currentState()
		next.TreeMethod = id
		if defaults := c.panel.TreeDefaultParams[id]; defaults != nil {
			next.TreeParams = cloneStringMapTUI(defaults)
		} else if i := canvasTreeMethodIndex(c.panel.TreeMethods, id); i >= 0 {
			next.TreeParams = canvasTreeMethodDefaults(c.panel.TreeMethods[i])
		}
		next.CurrentControl = 2
		c.panel.State = next
		c.rebuildUI()
		c.applyState(next)
	})
	module.AddItem(treeMethodDropDown, 1, 0, false)
	fields = append(fields, canvasTreePanelField{primitive: treeMethodDropDown, group: 0})
	methodIndex := canvasTreeMethodIndex(c.panel.TreeMethods, state.TreeMethod)
	if methodIndex >= 0 {
		for _, param := range c.panel.TreeMethods[methodIndex].Parameters {
			if param.Section {
				module.AddItem(sectionHeader(firstNonEmptyText(param.Label, "Parameters")), 1, 0, false)
				continue
			}
			if !canvasTreeParamVisible(param, state.TreeParams) {
				continue
			}
			if param.ReadOnly {
				text := canvasTreeReadOnlyParamText(param, state.TreeParams)
				module.AddItem(textBlock(text), maxInt(1, len(splitSidebarLines(text))), 0, false)
				continue
			}
			primitive, field, height := c.controlForParam(param, state.TreeParams, func(value string) {
				next := c.currentState()
				if next.TreeParams == nil {
					next.TreeParams = map[string]string{}
				}
				next.TreeParams[param.ID] = value
				if canvasTreeParamMayAffectVisibility(param.ID) {
					c.panel.State = next
					c.rebuildUI()
				}
				c.applyState(next)
			})
			module.AddItem(primitive, height, 0, false)
			fields = append(fields, field)
		}
	}
	if strings.TrimSpace(c.panel.Status) != "" {
		module.AddItem(sectionHeader("Runtime"), 1, 0, false)
		module.AddItem(textBlock(c.panel.Status), maxInt(2, len(splitSidebarLines(c.panel.Status))), 0, false)
	}
	body.AddItem(module, 0, 1, true)
	return body, fields
}

func (c *canvasTreePanelPrimitive) buildExtraTreePage(definition CanvasTreeSettingsPage, pageIndex int) (*buttonFlex, []canvasTreePanelField) {
	state := c.currentState()
	body := newButtonFlex()
	module := newButtonFlex()
	module.SetBorder(true)
	module.SetTitle(" " + firstNonEmptyText(definition.Title, "IQ-TREE settings") + " ")
	module.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(module.Box, true)
	attachFocusBorder(module.Box)
	fields := make([]canvasTreePanelField, 0, len(definition.Parameters))
	for _, param := range definition.Parameters {
		if param.Section {
			module.AddItem(sectionHeader(firstNonEmptyText(param.Label, "Parameters")), 1, 0, false)
			continue
		}
		if param.ReadOnly {
			text := canvasTreeReadOnlyParamText(param, state.TreeParams)
			module.AddItem(textBlock(text), maxInt(1, len(splitSidebarLines(text))), 0, false)
			continue
		}
		primitive, field, height := c.controlForParam(param, state.TreeParams, func(value string) {
			next := c.currentState()
			if next.TreeParams == nil {
				next.TreeParams = map[string]string{}
			}
			next.TreeParams[param.ID] = value
			next.CurrentControl = pageIndex
			c.applyState(next)
		})
		module.AddItem(primitive, height, 0, false)
		fields = append(fields, field)
	}
	body.AddItem(module, 0, 1, true)
	return body, fields
}

func cloneStringMapTUI(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func canvasTreeParamVisible(param CanvasTreeParameter, params map[string]string) bool {
	id := strings.ToLower(strings.TrimSpace(param.ID))
	switch id {
	case "iqtree.model_custom":
		return strings.EqualFold(canvasTreeParamByID(params, "iqtree.model"), "CUSTOM")
	case "iqtree.starting_tree_file":
		return strings.EqualFold(canvasTreeParamByID(params, "iqtree.starting_tree"), "FILE")
	case "gamma_parameter", "discrete_gamma_categories":
		return strings.Contains(strings.ToLower(canvasTreeParamByID(params, "rates_among_sites")), "gamma")
	case "number_of_initial_trees":
		return strings.Contains(strings.ToLower(canvasTreeParamByID(params, "initial_tree_for_ml")), "multiple")
	case "initial_tree_file":
		return strings.Contains(strings.ToLower(canvasTreeParamByID(params, "initial_tree_for_ml")), "use tree from file")
	case "bootstrap_replicates":
		value := strings.ToLower(canvasTreeParamByID(params, "phylogeny_test"))
		return strings.Contains(value, "bootstrap")
	case "site_coverage_cutoff":
		return strings.Contains(strings.ToLower(canvasTreeParamByID(params, "gaps_missing_data")), "partial")
	case "initial_trees_random_addition":
		method := strings.ToLower(canvasTreeParamByID(params, "mp_search_method"))
		return !(strings.Contains(method, "min-mini") || strings.Contains(method, "max-mini") || strings.Contains(method, "branch-&-bound"))
	case "mp_search_level":
		method := strings.ToLower(canvasTreeParamByID(params, "mp_search_method"))
		return !strings.Contains(method, "max-mini") && !strings.Contains(method, "branch-&-bound")
	case "number_of_threads":
		if strings.TrimSpace(canvasTreeParamByID(params, "ml_heuristic_method")) != "" {
			return true
		}
		return strings.Contains(strings.ToLower(canvasTreeParamByID(params, "phylogeny_test")), "bootstrap")
	default:
		return true
	}
}

func canvasTreeParamByID(params map[string]string, id string) string {
	if params == nil {
		return ""
	}
	for key, value := range params {
		if strings.EqualFold(strings.TrimSpace(key), strings.TrimSpace(id)) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func canvasTreeReadOnlyParamText(param CanvasTreeParameter, params map[string]string) string {
	label := firstNonEmptyText(param.Label, param.ID)
	value := canvasTreeParamValue(params, param)
	if strings.TrimSpace(value) == "" {
		value = param.Default
	}
	if strings.TrimSpace(value) == "" {
		return label
	}
	return label + ": " + strings.TrimSpace(value)
}

func canvasTreeParamMayAffectVisibility(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "rates_among_sites", "initial_tree_for_ml", "phylogeny_test", "gaps_missing_data", "mp_search_method", "iqtree.model", "iqtree.starting_tree":
		return true
	default:
		return false
	}
}

func (c *canvasTreePanelPrimitive) newDisplayNameDropDown(current string, onChange func(string)) *tview.DropDown {
	options := make([]string, 0, len(c.panel.DisplayNameSources))
	values := make([]string, 0, len(c.panel.DisplayNameSources))
	currentIndex := 0
	for i, choice := range c.panel.DisplayNameSources {
		options = append(options, firstNonEmptyText(choice.Label, choice.Value))
		values = append(values, strings.TrimSpace(choice.Value))
		if strings.EqualFold(strings.TrimSpace(choice.Value), strings.TrimSpace(current)) {
			currentIndex = i
		}
	}
	dropDown := tview.NewDropDown().SetLabel("Show column ")
	dropDown.SetOptions(options, nil)
	dropDown.SetCurrentOption(currentIndex)
	dropDown.SetSelectedFunc(func(_ string, index int) {
		if index >= 0 && index < len(values) && onChange != nil {
			onChange(values[index])
		}
	})
	dropDown.SetFieldBackgroundColor(colorPanel)
	dropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	dropDown.SetLabelColor(tview.Styles.PrimaryTextColor)
	return dropDown
}

func (c *canvasTreePanelPrimitive) newValueDropDown(label string, choices []Choice, current string, onChange func(string)) *tview.DropDown {
	options := make([]string, 0, len(choices))
	values := make([]string, 0, len(choices))
	currentIndex := canvasTreeChoiceIndex(choices, current)
	for _, choice := range choices {
		options = append(options, firstNonEmptyText(choice.Label, choice.Value))
		values = append(values, strings.TrimSpace(choice.Value))
	}
	dropDown := tview.NewDropDown().SetLabel(strings.TrimSpace(label) + " ")
	dropDown.SetOptions(options, nil)
	if currentIndex >= 0 {
		dropDown.SetCurrentOption(currentIndex)
	}
	dropDown.SetSelectedFunc(func(_ string, index int) {
		if index < 0 || index >= len(values) {
			return
		}
		if onChange != nil {
			onChange(values[index])
		}
	})
	dropDown.SetFieldBackgroundColor(colorPanel)
	dropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	dropDown.SetLabelColor(tview.Styles.PrimaryTextColor)
	return dropDown
}

func (c *canvasTreePanelPrimitive) newChoiceDropDown(label string, methods []CanvasTreeMethod, current string, onChange func(string)) *tview.DropDown {
	options := make([]string, 0, len(methods))
	values := make([]string, 0, len(methods))
	currentIndex := 0
	for i, method := range methods {
		options = append(options, firstNonEmptyText(method.Label, method.ID))
		values = append(values, strings.TrimSpace(method.ID))
		if strings.EqualFold(strings.TrimSpace(method.ID), strings.TrimSpace(current)) {
			currentIndex = i
		}
	}
	dropDown := tview.NewDropDown().SetLabel(label + " ")
	dropDown.SetOptions(options, nil)
	dropDown.SetCurrentOption(currentIndex)
	dropDown.SetSelectedFunc(func(_ string, index int) {
		if index >= 0 && index < len(values) && onChange != nil {
			onChange(values[index])
		}
	})
	dropDown.SetFieldBackgroundColor(colorPanel)
	dropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	dropDown.SetLabelColor(tview.Styles.PrimaryTextColor)
	return dropDown
}

func (c *canvasTreePanelPrimitive) controlForParam(param CanvasTreeParameter, params map[string]string, onChange func(string)) (tview.Primitive, canvasTreePanelField, int) {
	value := canvasTreeParamValue(params, param)
	if strings.EqualFold(strings.TrimSpace(param.ID), "guide_tree") || strings.EqualFold(strings.TrimSpace(param.ID), "initial_tree_file") {
		label := firstNonEmptyText(param.Label, param.ID)
		button := newActionButtonModule(label+"...", func() {
			if c.editText == nil {
				return
			}
			c.editText(label, canvasTreeParamValue(params, param), func(text string) {
				onChange(strings.TrimSpace(text))
			})
		})
		return button, canvasTreePanelField{primitive: button, group: 0}, 1
	}
	if len(param.Options) > 0 || strings.EqualFold(param.Kind, "picklist") {
		if canvasTreeLooksBooleanOptions(param.Options) {
			box := newCheckboxModule(firstNonEmptyText(param.Label, param.ID), func() bool {
				return canvasTreeCheckboxChecked(canvasTreeParamValue(params, param), param.Options)
			}, func() {
				checked := canvasTreeCheckboxChecked(canvasTreeParamValue(params, param), param.Options)
				onChange(canvasTreeCheckboxValue(param.Options, !checked))
			})
			box.SetBorder(false)
			return box, canvasTreePanelField{primitive: box, group: 0}, 1
		}
		options := append([]string(nil), param.Options...)
		currentIndex := 0
		for i, option := range options {
			if strings.EqualFold(strings.TrimSpace(option), strings.TrimSpace(value)) {
				currentIndex = i
				break
			}
		}
		dropDown := tview.NewDropDown().SetLabel(firstNonEmptyText(param.Label, param.ID) + " ")
		dropDown.SetOptions(options, nil)
		dropDown.SetCurrentOption(currentIndex)
		dropDown.SetSelectedFunc(func(text string, index int) {
			if index >= 0 && index < len(options) {
				onChange(strings.TrimSpace(options[index]))
			} else {
				onChange(strings.TrimSpace(text))
			}
		})
		dropDown.SetFieldBackgroundColor(colorPanel)
		dropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
		dropDown.SetLabelColor(tview.Styles.PrimaryTextColor)
		return dropDown, canvasTreePanelField{primitive: dropDown, group: 0}, 1
	}
	input := tview.NewInputField().
		SetLabel(firstNonEmptyText(param.Label, param.ID) + " ").
		SetText(value).
		SetFieldWidth(10)
	input.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	input.SetLabelColor(tview.Styles.PrimaryTextColor)
	input.SetFieldBackgroundColor(colorPanel)
	input.SetChangedFunc(func(text string) {
		onChange(strings.TrimSpace(text))
	})
	return input, canvasTreePanelField{primitive: input, input: input, group: 0}, 1
}

func treeFocusShortcutActive(event *tcell.EventKey, expanded bool) bool {
	return expanded && shortcutMatchesEvent(ShortcutTreeFocus, event)
}

func treePreviewShortcutActive(event *tcell.EventKey, expanded bool) bool {
	return expanded && shortcutMatchesEvent(ShortcutPreview, event)
}

func rebuildBlastRunContentLayout(content *tview.Flex, left tview.Primitive, right tview.Primitive, treePanel tview.Primitive, listWidth int, treePanelExpanded bool, treeFocused bool, listFocused bool) {
	if content == nil {
		return
	}
	content.Clear()
	if listWidth <= 0 {
		listWidth = 18
	}
	content.AddItem(left, listWidth, 0, listFocused && !treeFocused)
	content.AddItem(right, 0, 1, !listFocused && !treeFocused)
	if treePanelExpanded && treePanel != nil {
		content.AddItem(treePanel, canvasTreePanelWidth, 0, treeFocused)
	}
}

func canvasTreePanelCanOpen(screenWidth int) bool {
	return true
}

func canvasTreePanelWidthMessage(screenWidth int) string {
	return fmt.Sprintf("The system tree tools need at least %d terminal columns so the Canvas table remains usable with the fixed %d-column tree panel. Current width: %d. Please widen the terminal and press %s again.", canvasTreePanelWidth+canvasTreeMinimumLeftWidth, canvasTreePanelWidth, maxInt(0, screenWidth), ShortcutTreeTools)
}

func newCheckboxModule(label string, checked func() bool, toggle func()) *checkboxModule {
	return &checkboxModule{
		Box:     tview.NewBox(),
		label:   strings.TrimSpace(label),
		checked: checked,
		toggle:  toggle,
		enabled: func() bool { return true },
	}
}

func newBlastRunSidebar() *blastRunSidebar {
	sidebar := &blastRunSidebar{Box: tview.NewBox()}
	sidebar.SetBorder(true)
	sidebar.SetTitle(" BLAST queries ")
	sidebar.SetTitleAlign(tview.AlignCenter)
	return sidebar
}

func (b *blastRunSidebar) SetItems(items []blastRunSidebarItem) {
	b.items = append([]blastRunSidebarItem(nil), items...)
	b.clamp()
}

func (b *blastRunSidebar) SetCurrentItem(index int) {
	b.current = index
	b.clamp()
	b.keepCurrentVisible()
}

func (b *blastRunSidebar) GetOffset() int {
	b.clamp()
	return b.offset
}

func (b *blastRunSidebar) SetOffset(offset int) {
	b.offset = offset
	b.clamp()
}

func (b *blastRunSidebar) SetChangedFunc(changed func(index int)) {
	b.changed = changed
}

func (b *blastRunSidebar) clamp() {
	if len(b.items) == 0 {
		b.current = 0
		b.offset = 0
		return
	}
	if b.current < 0 {
		b.current = 0
	}
	if b.current >= len(b.items) {
		b.current = len(b.items) - 1
	}
	maxOffset := b.totalRows() - 1
	if b.offset < 0 {
		b.offset = 0
	}
	if b.offset > maxOffset {
		b.offset = maxOffset
	}
}

func (b *blastRunSidebar) keepCurrentVisible() {
	_, _, _, height := b.GetInnerRect()
	if height <= 0 {
		return
	}
	top := b.itemStartRow(b.current)
	bottom := top + b.itemHeight(b.current) - 1
	if top < b.offset {
		b.offset = top
	} else if bottom >= b.offset+height {
		b.offset = bottom - height + 1
	}
	b.clamp()
}

func (b *blastRunSidebar) itemHeight(index int) int {
	if index < 0 || index >= len(b.items) {
		return 0
	}
	height := 2
	if len(b.items[index].Secondary) > 0 {
		height += len(b.items[index].Secondary)
	}
	return height
}

func (b *blastRunSidebar) itemStartRow(index int) int {
	if index <= 0 {
		return 0
	}
	if index > len(b.items) {
		index = len(b.items)
	}
	row := 0
	for i := 0; i < index; i++ {
		row += b.itemHeight(i)
	}
	return row
}

func (b *blastRunSidebar) totalRows() int {
	total := 0
	for i := range b.items {
		total += b.itemHeight(i)
	}
	return total
}

func (b *blastRunSidebar) rowToItem(physicalRow int) (int, int) {
	if physicalRow < 0 {
		return -1, 0
	}
	row := 0
	for i := range b.items {
		height := b.itemHeight(i)
		if physicalRow < row+height {
			return i, physicalRow - row
		}
		row += height
	}
	return -1, 0
}

func (b *blastRunSidebar) choose(index int) {
	if index < 0 || index >= len(b.items) {
		return
	}
	changed := index != b.current
	b.current = index
	b.keepCurrentVisible()
	if changed && b.changed != nil {
		b.changed(index)
	}
}

func (b *blastRunSidebar) Draw(screen tcell.Screen) {
	b.Box.DrawForSubclass(screen, b)
	innerX, innerY, innerWidth, innerHeight := b.GetInnerRect()
	if innerWidth <= 0 || innerHeight <= 0 {
		return
	}
	b.clamp()
	selectedStyle := tcell.StyleDefault.Background(tview.Styles.ContrastBackgroundColor).Foreground(colorText)
	primaryStyle := tcell.StyleDefault.Background(tview.Styles.PrimitiveBackgroundColor).Foreground(tview.Styles.PrimaryTextColor)
	secondaryStyle := tcell.StyleDefault.Background(tview.Styles.PrimitiveBackgroundColor).Foreground(tview.Styles.SecondaryTextColor)
	for row := 0; row < innerHeight; row++ {
		physicalRow := b.offset + row
		itemIndex, lineIndex := b.rowToItem(physicalRow)
		if itemIndex < 0 || itemIndex >= len(b.items) {
			continue
		}
		item := b.items[itemIndex]
		text := item.Primary
		style := primaryStyle
		if lineIndex > 0 && lineIndex <= len(item.Secondary) {
			text = "  " + item.Secondary[lineIndex-1]
			style = secondaryStyle
		} else if lineIndex == b.itemHeight(itemIndex)-1 {
			text = "  " + item.Lines
			style = secondaryStyle
		}
		if itemIndex == b.current {
			style = selectedStyle
		}
		for x := 0; x < innerWidth; x++ {
			screen.SetContent(innerX+x, innerY+row, ' ', nil, style)
		}
		printStyledText(screen, innerX, innerY+row, innerWidth, style, text)
	}
}

func (b *blastRunSidebar) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return b.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		switch event.Key() {
		case tcell.KeyUp:
			b.choose(b.current - 1)
		case tcell.KeyDown:
			b.choose(b.current + 1)
		case tcell.KeyHome:
			b.choose(0)
		case tcell.KeyEnd:
			b.choose(len(b.items) - 1)
		case tcell.KeyPgUp:
			_, _, _, height := b.GetInnerRect()
			b.choose(b.current - maxInt(1, height/maxInt(1, b.itemHeight(b.current))))
		case tcell.KeyPgDn:
			_, _, _, height := b.GetInnerRect()
			b.choose(b.current + maxInt(1, height/maxInt(1, b.itemHeight(b.current))))
		}
	})
}

func (b *blastRunSidebar) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return b.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if event == nil || !b.InRect(event.Position()) {
			return false, nil
		}
		x, y := event.Position()
		innerX, innerY, innerWidth, innerHeight := b.GetInnerRect()
		if x < innerX || x >= innerX+innerWidth || y < innerY || y >= innerY+innerHeight {
			return false, nil
		}
		switch action {
		case tview.MouseLeftDown:
			if setFocus != nil {
				setFocus(b)
			}
			return true, nil
		case tview.MouseLeftClick:
			if setFocus != nil {
				setFocus(b)
			}
			itemIndex, _ := b.rowToItem(b.offset + y - innerY)
			b.choose(itemIndex)
			return true, nil
		case tview.MouseScrollUp:
			b.offset--
			b.clamp()
			return true, nil
		case tview.MouseScrollDown:
			b.offset++
			b.clamp()
			return true, nil
		}
		return false, nil
	})
}

func (t *rowSelectionTable) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	base := t.Table.MouseHandler()
	return t.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if event == nil || !t.InRect(event.Position()) {
			return false, nil
		}
		if action == tview.MouseLeftDown || action == tview.MouseLeftClick {
			if setFocus != nil {
				setFocus(t)
			}
		}
		switch action {
		case tview.MouseScrollLeft:
			t.scrollColumns(-1)
			return true, t
		case tview.MouseScrollRight:
			t.scrollColumns(1)
			return true, t
		case tview.MouseScrollUp:
			if event.Modifiers()&tcell.ModShift != 0 {
				t.scrollColumns(-1)
				return true, t
			}
		case tview.MouseScrollDown:
			if event.Modifiers()&tcell.ModShift != 0 {
				t.scrollColumns(1)
				return true, t
			}
		}
		if base != nil {
			return base(action, event, setFocus)
		}
		return false, nil
	})
}

func (t *rowSelectionTable) scrollColumns(delta int) {
	if t == nil || delta == 0 {
		return
	}
	rowOffset, columnOffset := t.GetOffset()
	columnOffset += delta
	if columnOffset < 0 {
		columnOffset = 0
	}
	maxOffset := t.GetColumnCount() - rowSelectionFirstDataColumn - 1
	if maxOffset < 0 {
		maxOffset = 0
	}
	if columnOffset > maxOffset {
		columnOffset = maxOffset
	}
	t.SetOffset(rowOffset, columnOffset)
}

func (c *checkboxModule) toggleChecked() {
	if c == nil || c.toggle == nil || (c.enabled != nil && !c.enabled()) {
		return
	}
	c.toggle()
}

func (c *checkboxModule) SetEnabled(enabled func() bool) *checkboxModule {
	if c != nil {
		c.enabled = enabled
	}
	return c
}

func (c *checkboxModule) Draw(screen tcell.Screen) {
	c.Box.DrawForSubclass(screen, c)
	x, y, width, height := c.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	checked := false
	if c.checked != nil {
		checked = c.checked()
	}
	marker := "[ ]"
	markerStyle := tcell.StyleDefault.Foreground(colorSelectionOff).Background(tview.Styles.PrimitiveBackgroundColor)
	if checked {
		marker = "[x]"
		markerStyle = tcell.StyleDefault.Foreground(colorSelectionOn).Background(tview.Styles.PrimitiveBackgroundColor)
	}
	textStyle := tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor)
	if c.enabled != nil && !c.enabled() {
		markerStyle = tcell.StyleDefault.Foreground(colorMuted).Background(tview.Styles.PrimitiveBackgroundColor)
		textStyle = tcell.StyleDefault.Foreground(colorMuted).Background(tview.Styles.PrimitiveBackgroundColor)
	}
	if c.HasFocus() && (c.enabled == nil || c.enabled()) {
		textStyle = tcell.StyleDefault.Foreground(colorAction).Background(tview.Styles.PrimitiveBackgroundColor).Bold(true)
	}
	lineY := y
	if height == 1 {
		lineY = y + height/2
	}
	labelX := x + 5
	labelWidth := maxInt(0, width-5)
	printStyledText(screen, x+1, lineY, width-1, markerStyle, marker)
	label := c.label
	if label == "" {
		label = "Option"
	}
	for i, line := range wrapPlainText(label, labelWidth) {
		if i >= height {
			break
		}
		printStyledText(screen, labelX, y+i, labelWidth, textStyle, line)
	}
}

func (c *checkboxModule) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return c.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if event == nil {
			return
		}
		if event.Key() == tcell.KeyRune && event.Rune() == ' ' {
			c.toggleChecked()
		}
	})
}

func (c *checkboxModule) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return c.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if event == nil || !c.InRect(event.Position()) {
			return false, nil
		}
		if c.enabled != nil && !c.enabled() {
			// Match native disabled controls: keep the current value and consume
			// the click without moving focus or invoking the change callback.
			return true, nil
		}
		if action == tview.MouseLeftDown {
			if setFocus != nil {
				setFocus(c)
			}
			return true, nil
		}
		if action == tview.MouseLeftClick {
			if setFocus != nil {
				setFocus(c)
			}
			c.toggleChecked()
			return true, nil
		}
		return false, nil
	})
}

func newActionButtonModule(label string, action func()) *actionButtonModule {
	return &actionButtonModule{Box: tview.NewBox(), label: strings.TrimSpace(label), action: action}
}

func (b *actionButtonModule) activate() {
	if b == nil || b.action == nil {
		return
	}
	b.action()
}

func (b *actionButtonModule) Draw(screen tcell.Screen) {
	b.Box.DrawForSubclass(screen, b)
	x, y, width, height := b.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	style := tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor)
	if b.HasFocus() {
		style = tcell.StyleDefault.Foreground(colorAction).Background(tview.Styles.PrimitiveBackgroundColor).Bold(true)
	}
	label := strings.TrimSpace(b.label)
	if label == "" {
		label = ButtonOpen
	}
	text := "[ " + label + " ]"
	printStyledText(screen, x+1, y+height/2, maxInt(0, width-1), style, text)
}

func (b *actionButtonModule) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return b.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if event == nil {
			return
		}
		if event.Key() == tcell.KeyEnter || (event.Key() == tcell.KeyRune && event.Rune() == ' ') {
			b.activate()
		}
	})
}

func (b *actionButtonModule) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return b.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if event == nil || !b.InRect(event.Position()) {
			return false, nil
		}
		if action == tview.MouseLeftDown {
			if setFocus != nil {
				setFocus(b)
			}
			return true, nil
		}
		if action == tview.MouseLeftClick {
			if setFocus != nil {
				setFocus(b)
			}
			b.activate()
			return true, nil
		}
		return false, nil
	})
}

type rowSelectionGroup struct {
	Label    string
	Rows     []int
	Explicit bool
}

type rowSelectionDisplayRow struct {
	IsGroup     bool
	Group       string
	OriginalRow int
}

type tableSortValue struct {
	text      string
	lowerText string
	number    float64
	isNumeric bool
}

type RowSelectionResult struct {
	Selected        []bool
	FilterFlags     []bool
	FilterRequested bool
	GenerateFile    bool
	Action          string
	ActionRow       int
	DoneAll         bool
	Nav             NavAction
	State           RowSelectionState
}

type TaskPage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Description string
	Initial     string
	Total       int
	AllowCancel bool
	CancelError error
}

func taskPageAllowCancel(page TaskPage) bool {
	return page.AllowCancel || page.CancelError != nil
}

type InfoPage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Message     string
	AllowBack   bool
	AllowHome   bool
	ConfirmText string
	Hints       []string
}

type InfoResult struct {
	Nav NavAction
}

type Action struct {
	Value         string
	Label         string
	Shortcut      string
	Primary       bool
	LeftPrimary   bool
	ListOnly      bool
	TableOnly     bool
	RequiresItems bool
}

type ActionModalPage struct {
	Breadcrumb   string
	Path         []string
	Title        string
	Message      string
	Actions      []Action
	ConfirmText  string
	ConfirmValue string
}

type ActionModalResult struct {
	Value string
	Nav   NavAction
}

type SmallTextInputModalPage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Label       string
	Initial     string
	ConfirmText string
}

type SmallTextInputModalResult struct {
	Text string
	Nav  NavAction
}

type RecoveryModalPage struct {
	Breadcrumb string
	Path       []string
	Title      string
	Message    string
	AllowSkip  bool
	AllowBack  bool
}

type ChoiceModalPage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Message     string
	Choices     []Choice
	ConfirmText string
	AllowClose  bool
}

type ExportSettingsPage struct {
	Breadcrumb             string
	Path                   []string
	Title                  string
	Message                string
	FileLabel              string
	FileInitial            string
	FolderLabel            string
	FolderInitial          string
	AllowFolder            bool
	AllowEmptyFile         bool
	ReportLabel            string
	ReportInitial          bool
	SessionLabel           string
	SessionInitial         bool
	SnapshotOnly           bool
	ShowReport             bool
	ShowSession            bool
	WriteText              bool
	WriteExcel             bool
	WriteRawExcel          bool
	ShowWriteText          bool
	ShowWriteExcel         bool
	ShowWriteRawExcel      bool
	ShowFastaHeaderMode    bool
	ShowAllRowsFasta       bool
	FastaHeaderMode        string
	UsePhgoHeader          bool
	ShowFamilyQueryPrepend bool
	PrependOnlyFirstQuery  bool
	AllowBack              bool
	AllowHome              bool
	ConfirmText            string
}

type ExportSettingsResult struct {
	FileName              string
	FolderName            string
	WriteReport           bool
	WriteSession          bool
	WriteText             bool
	WriteExcel            bool
	WriteRawExcel         bool
	WriteAllRows          bool
	FastaHeaderMode       string
	UsePhgoHeader         bool
	PrependOnlyFirstQuery bool
	Nav                   NavAction
}

type BlastParametersPage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Message     string
	Programs    []string
	Initial     model.BlastRequest
	AllowBack   bool
	ConfirmText string
}

type BlastParametersResult struct {
	Request model.BlastRequest
	Nav     NavAction
}

type ExternalReferencePage struct {
	Breadcrumb           string
	Path                 []string
	Title                string
	Message              string
	AutoLabelLabel       string
	AutoLabelInitial     bool
	UniProtLabel         string
	UniProtInitial       bool
	InterProLabel        string
	InterProInitial      bool
	InterProSettings     InterProConservedRegionSettings
	MotifCheckerInitial  bool
	MotifPatternsInitial string
	AllowBack            bool
	AllowHome            bool
	ConfirmText          string
}

type ExternalReferenceResult struct {
	AutoLabelBlastHits bool
	UseUniProt         bool
	UseInterPro        bool
	InterProSettings   InterProConservedRegionSettings
	MotifChecker       model.MotifCheckerSettings
	Nav                NavAction
}

type BlastFilterPage struct {
	Breadcrumb  string
	Path        []string
	Title       string
	Message     string
	Settings    BlastFilterSettings
	AllowBack   bool
	AllowHome   bool
	ConfirmText string
}

type BlastFilterResult struct {
	Settings    BlastFilterSettings
	ClearFilter bool
	Nav         NavAction
}

type FamilyBlastPage struct {
	Breadcrumb              string
	Path                    []string
	Title                   string
	Message                 string
	Reference               string
	Groups                  []FamilyBlastGroup
	PreviewNote             string
	PreviewUngrouped        []string
	PreviewUngroupedMembers []FamilyBlastMember
	Settings                FamilyBlastSettings
	AllowBack               bool
	AllowHome               bool
	ConfirmText             string
}

type FamilyBlastGroup struct {
	Name    string
	Labels  []string
	Members []FamilyBlastMember
	Queries int
}

type FamilyBlastCustomGroup struct {
	Name    string
	Labels  []string
	Members []FamilyBlastMember
}

type FamilyBlastMember struct {
	LabelName         string
	ProteinID         string
	Aliases           []string
	OriginalLabelName string
	SourceKey         string
}

type FamilyBlastCustomizePage struct {
	Breadcrumb       string
	Path             []string
	Title            string
	Message          string
	Groups           []FamilyBlastCustomGroup
	Ungrouped        []string
	UngroupedMembers []FamilyBlastMember
	AllowBack        bool
	AllowHome        bool
	ConfirmText      string
}

type FamilyBlastResult struct {
	Settings     FamilyBlastSettings
	CustomGroups []FamilyBlastCustomGroup
	Nav          NavAction
}

type FamilyBlastSettings struct {
	Enabled                    bool
	GroupByDetectedPrefix      bool
	MergeAllQueries            bool
	MergeRowsByTarget          bool
	KeepBestHitPerTarget       bool
	PrependOnlyFirstQuery      bool
	CustomizeGroups            bool
	MinimumGroupSize           string
	StripLeadingSpeciesPrefix  bool
	StripTrailingQueryIndex    bool
	StripAfterNumberSuffix     bool
	NormalizeInnerPunctuation  bool
	StripTerminalSubtypeSuffix bool
	KeepDistinctQuerySubgroups bool
	UseUniProtReference        bool
	UseInterProReference       bool
	RankingTieBreakerOrder     string
}

type BlastFilterSettings struct {
	MinIdentityPercent                        string
	MinAlignQueryCoveragePercent              string
	MaxEValue                                 string
	UseTargetCanonicalLengthRatio             bool
	RequireTargetCanonicalLengthRatio         bool
	MinTargetCanonicalLengthPercent           string
	MaxTargetCanonicalLengthPercent           string
	UseTargetQueryLengthRatio                 bool
	RequireTargetQueryLengthRatio             bool
	MinTargetQueryLengthPercent               string
	MaxTargetQueryLengthPercent               string
	RequireUniProtAccession                   bool
	PreferUniProtReviewed                     bool
	RejectUniProtFragments                    bool
	RejectUniProtSequenceCautions             bool
	InterProDomainMode                        string
	RequireInterProConservedRegion            bool
	AllowInterProPartial                      bool
	RejectInterProMissing                     bool
	RejectInterProUncertain                   bool
	MinInterProCoveragePercent                string
	RequireInterProCoverageWhenUsed           bool
	AllowStrongBlastFallbackWithoutReferences bool
	StrongBlastFallbackMinIdentityPercent     string
	StrongBlastFallbackMaxEValue              string
	StrongBlastFallbackMinTargetQueryPercent  string
	StrongBlastFallbackMaxTargetQueryPercent  string
	RequireFamilyConsensusForStrongFallback   bool
	StrongFallbackMinFamilyConsensusSupport   string
	StrongFallbackMinFamilyConsensusPercent   string
	UseFamilySemanticAgreement                bool
	RequireFamilySemanticAgreement            bool
	FamilySemanticMinTokenMatches             string
	FamilySemanticMinAgreementPercent         string
	FamilySemanticAllowStrongReferenceBypass  bool
	KeepBestIsoformPerTargetGene              bool
	KeepTopHitsPerQuery                       bool
	TopHitsPerQuery                           string
	RankingTieBreakerOrder                    string
	PreferHigherFilterScoreWhenRanking        bool
	PreferLowerEValueWhenTies                 bool
	PreferHigherIdentityWhenTies              bool
	PreferHigherCoverageWhenTies              bool
	PreferHigherReferenceScoreWhenTies        bool
	PreferHigherBitscoreWhenTies              bool
	RejectIfAnyHardRuleFails                  bool
	EnableSoftScore                           bool
	MinSoftScore                              string
	IdentityWeight                            string
	CoverageWeight                            string
	LengthRatioWeight                         string
	TargetQueryLengthWeight                   string
	InterProWeight                            string
	InterProPartialWeight                     string
	InterProCoverageWeight                    string
	UniProtReviewedWeight                     string
	UniProtAnnotationWeight                   string
	FamilySemanticAgreementWeight             string
	PenaltySequenceCaution                    string
	PenaltyFragment                           string
	InterProPresentReferenceScore             string
	InterProPartialReferenceScore             string
	InterProUncertainReferenceScore           string
	InterProMissingReferencePenalty           string
	InterProCoverageReferenceDivisor          string
	UniProtAccessionReferenceScore            string
	UniProtReviewedReferenceScore             string
	UniProtAnnotationReferenceScore           string
	FamilySemanticReferenceScore              string
	FragmentReferencePenaltyMultiplier        string
	SequenceCautionReferencePenaltyMultiplier string
	LengthNearDistancePercent                 string
	LengthNearReferenceScore                  string
	LengthAcceptableDistancePercent           string
	LengthAcceptableReferenceScore            string
	LengthFarDistancePercent                  string
	LengthFarReferencePenalty                 string
}

type InterProConservedRegionSettings struct {
	CompareWithQuery       bool
	UsePfamAccession       bool
	UseInterProAccession   bool
	UseSignatureAccession  bool
	UseEntryType           bool
	UseEntryName           bool
	UseCoverage            bool
	UseMatchRegions        bool
	PresentMinCoverage     string
	PartialMinCoverage     string
	PresentMinMatchedItems string
	PartialMinMatchedItems string
}

type SearchPage struct {
	Breadcrumb       string
	Path             []string
	Title            string
	Description      string
	Label            string
	Initial          string
	Placeholder      string
	Choices          []Choice
	Filter           func(query string, choices []Choice) []Choice
	OnVisibleChoices func(query string, visible []Choice, refresh func([]Choice))
	AllowBack        bool
	AllowHome        bool
	Hints            []string
}

type SearchResult struct {
	Value string
	Query string
	Nav   NavAction
}

func RunChoicePage(page ChoicePage) (ChoiceResult, error) {
	if len(page.Choices) == 0 {
		return ChoiceResult{}, fmt.Errorf("missing choices")
	}

	app := newApp()
	var result ChoiceResult
	list := tview.NewList()
	for i, choice := range page.Choices {
		shortcut := rune(0)
		if strings.TrimSpace(choice.Value) != "" {
			shortcut = rune('1' + i)
		}
		list.AddItem(choice.Label, indentSecondary(choice.Description), shortcut, nil)
	}
	list.SetBorder(true)
	list.SetTitle(" " + trimColon(page.Title) + " ")
	list.SetTitleAlign(tview.AlignCenter)
	list.ShowSecondaryText(true)
	list.SetMainTextColor(tview.Styles.PrimaryTextColor)
	list.SetSecondaryTextColor(tview.Styles.SecondaryTextColor)
	list.SetSelectedTextColor(colorText)
	list.SetSelectedBackgroundColor(tview.Styles.ContrastBackgroundColor)
	setFocusBorder(list.Box, true)
	attachFocusBorder(list.Box)

	confirm := func() {
		index := currentItem(list)
		if index < 0 || index >= len(page.Choices) || strings.TrimSpace(page.Choices[index].Value) == "" {
			moveChoiceSelection(list, page.Choices, 1)
			index = currentItem(list)
			if index < 0 || index >= len(page.Choices) || strings.TrimSpace(page.Choices[index].Value) == "" {
				return
			}
		}
		result.Value = page.Choices[index].Value
		app.Stop()
	}
	body := newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 2, 0, false)
	}
	body.AddItem(list, 0, 1, true)
	addButtonRow(body, navButtons(page.AllowBack, page.AllowHome, true, page.ConfirmText, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, confirm))
	addHints(body, page.Hints)

	setPageRoot(app, pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body))
	app.SetFocus(list)
	selectFirstChoice(list, page.Choices)
	installInputCapture(app, navCapture(app, page.AllowBack, page.AllowHome, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, keyBinding{Match: func(event *tcell.EventKey) bool {
		if selectionKey(event) && app.GetFocus() != list {
			app.SetFocus(list)
		}
		return false
	}}, keyBinding{Key: tcell.KeyEnter, Action: confirm}, keyBinding{Key: tcell.KeyUp, Action: func() { moveChoiceSelection(list, page.Choices, -1) }}, keyBinding{Key: tcell.KeyDown, Action: func() { moveChoiceSelection(list, page.Choices, 1) }}))

	if err := runApp(app); err != nil {
		return ChoiceResult{}, err
	}
	return result, nil
}

func selectFirstChoice(list *tview.List, choices []Choice) {
	if list == nil {
		return
	}
	for i, choice := range choices {
		if strings.TrimSpace(choice.Value) != "" {
			list.SetCurrentItem(i)
			return
		}
	}
	list.SetCurrentItem(0)
}

func RunGroupedChoicePage(page GroupedChoicePage) (ChoiceResult, error) {
	if len(page.Groups) == 0 {
		return ChoiceResult{}, fmt.Errorf("missing choice groups")
	}

	app := newApp()
	var result ChoiceResult
	table := tview.NewTable().
		SetBorders(false).
		SetSelectable(true, false)
	table.SetBorder(true)
	table.SetTitle(" " + trimColon(page.Title) + " ")
	table.SetTitleAlign(tview.AlignCenter)
	table.SetSelectedStyle(tcell.StyleDefault.Background(colorPanel).Foreground(colorAction).Bold(true))
	setFocusBorder(table.Box, true)
	attachFocusBorder(table.Box)

	rowValues := map[int]string{}
	optionRows := []int{}
	row := 0
	optionNumber := 1
	firstSelectableRow := -1
	initialRow := -1
	initialValue := strings.TrimSpace(page.Initial)
	for _, group := range page.Groups {
		groupLabel := strings.TrimSpace(group.Label)
		if groupLabel != "" {
			table.SetCell(row, 0, tview.NewTableCell(groupLabel).
				SetTextColor(colorAction).
				SetAttributes(tcell.AttrBold).
				SetSelectable(false))
			row++
			if description := strings.TrimSpace(group.Description); description != "" {
				table.SetCell(row, 1, tview.NewTableCell(indentSecondary(description)).
					SetTextColor(tview.Styles.SecondaryTextColor).
					SetExpansion(1).
					SetSelectable(false))
				row++
			}
		}
		for _, choice := range group.Choices {
			value := strings.TrimSpace(choice.Value)
			if value == "" {
				continue
			}
			numberText := fmt.Sprintf("(%d)", optionNumber)
			currentRow := row
			rowValues[currentRow] = value
			optionRows = append(optionRows, currentRow)
			if initialRow < 0 && initialValue != "" && strings.EqualFold(value, initialValue) {
				initialRow = currentRow
			}
			table.SetCell(currentRow, 0, tview.NewTableCell(numberText).
				SetTextColor(tview.Styles.SecondaryTextColor).
				SetAlign(tview.AlignRight).
				SetSelectable(true))
			table.SetCell(currentRow, 1, tview.NewTableCell(strings.TrimSpace(choice.Label)).
				SetTextColor(tview.Styles.PrimaryTextColor).
				SetAttributes(tcell.AttrBold).
				SetExpansion(1).
				SetSelectable(true))
			if firstSelectableRow < 0 {
				firstSelectableRow = currentRow
			}
			row++
			if description := strings.TrimSpace(choice.Description); description != "" {
				table.SetCell(row, 1, tview.NewTableCell(indentSecondary(description)).
					SetTextColor(tview.Styles.SecondaryTextColor).
					SetExpansion(1).
					SetSelectable(false))
				row++
			}
			optionNumber++
		}
		row++
	}
	if len(rowValues) == 0 {
		return ChoiceResult{}, fmt.Errorf("missing selectable choices")
	}

	selectRow := func(target int, delta int) {
		if delta == 0 {
			delta = 1
		}
		if target < 0 {
			target = firstSelectableRow
		}
		for step := 0; step <= row; step++ {
			if _, ok := rowValues[target]; ok {
				table.Select(target, 0)
				return
			}
			target = (target + delta + row + 1) % (row + 1)
		}
		table.Select(firstSelectableRow, 0)
	}
	confirm := func() {
		selectedRow, _ := table.GetSelection()
		value := rowValues[selectedRow]
		if strings.TrimSpace(value) == "" {
			selectRow(selectedRow, 1)
			selectedRow, _ = table.GetSelection()
			value = rowValues[selectedRow]
		}
		if strings.TrimSpace(value) == "" {
			return
		}
		result.Value = value
		app.Stop()
	}
	table.SetSelectedFunc(func(row int, _ int) {
		if _, ok := rowValues[row]; ok {
			confirm()
		}
	})

	body := newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 2, 0, false)
	}
	body.AddItem(table, 0, 1, true)
	addButtonRow(body, navButtons(page.AllowBack, page.AllowHome, true, page.ConfirmText, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, confirm))
	addHints(body, page.Hints)

	setPageRoot(app, pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body))
	app.SetFocus(table)
	if initialRow < 0 {
		initialRow = firstSelectableRow
	}
	table.Select(initialRow, 0)
	installInputCapture(app, navCapture(app, page.AllowBack, page.AllowHome, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, keyBinding{Match: func(event *tcell.EventKey) bool {
		if selectionKey(event) && app.GetFocus() != table {
			app.SetFocus(table)
		}
		return false
	}}, keyBinding{Key: tcell.KeyEnter, Action: confirm}, keyBinding{Key: tcell.KeyUp, Action: func() {
		current, _ := table.GetSelection()
		selectRow(current-1, -1)
	}}, keyBinding{Key: tcell.KeyDown, Action: func() {
		current, _ := table.GetSelection()
		selectRow(current+1, 1)
	}}, keyBinding{Match: func(event *tcell.EventKey) bool {
		return event.Key() == tcell.KeyRune && event.Rune() >= '1' && event.Rune() <= '9'
	}, ActionEvent: func(event *tcell.EventKey) {
		index := int(event.Rune() - '1')
		if index >= 0 && index < len(optionRows) {
			table.Select(optionRows[index], 0)
		}
	}}))

	if err := runApp(app); err != nil {
		return ChoiceResult{}, err
	}
	return result, nil
}

func RunTextInputPage(page TextInputPage) (TextInputResult, error) {
	app := newApp()
	var result TextInputResult
	input := tview.NewInputField().
		SetLabel(page.Label + " ").
		SetText(page.Initial).
		SetPlaceholder(page.Placeholder).
		SetFieldWidth(-1)
	input.SetBorder(true)
	input.SetTitle(" " + trimColon(page.Title) + " ")
	input.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(input.Box, true)
	attachFocusBorder(input.Box)

	pasteStatus := newPasteStatus(func() { app.SetFocus(input) })
	confirm := func() {
		text, err := pageInputText(page.RawInput, input.GetText())
		if err != nil {
			showInputFileError(pasteStatus, err)
			return
		}
		if text == "" && !page.AllowEmpty {
			return
		}
		result.Text = text
		app.Stop()
	}
	paste := func() {
		runInlinePaste(app, pasteStatus, func(text string) {
			if handler := input.PasteHandler(); handler != nil {
				handler(text, func(p tview.Primitive) { app.SetFocus(p) })
			}
		})
	}
	input.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			confirm()
		}
	})
	body := newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 3, 0, false)
	}
	inputFrame := clipPrimitive(input)
	body.AddItem(inputFrame, 3, 0, false)
	body.AddItem(pasteStatus.view, 1, 0, false)
	buttons := inputButtons(page.AllowBack, page.AllowHome, inputConfirmText(page.ConfirmText, page.SkipWhenEmpty, "", input.GetText()), "Enter", paste, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, confirm)
	input.SetChangedFunc(func(text string) {
		buttons.setPrimaryLabel(inputConfirmText(page.ConfirmText, page.SkipWhenEmpty, "", text))
	})
	addButtonRow(body, buttons)
	addHints(body, page.Hints)

	root := pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
	setPageRoot(app, root)
	app.SetFocus(inputFrame)
	installInputCapture(app, navCapture(app, page.AllowBack, page.AllowHome, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, keyBinding{Key: tcell.KeyCtrlV, Action: paste}))

	if err := runApp(app); err != nil {
		return TextInputResult{}, err
	}
	return result, nil
}

func RunMultiLinePage(page MultiLinePage) (MultiLineResult, error) {
	app := newApp()
	var result MultiLineResult
	area := tview.NewTextArea().
		SetText(page.Initial, true).
		SetPlaceholder("Type or paste text here.")
	area.SetBorder(true)
	area.SetTitle(" " + trimColon(page.Title) + " ")
	area.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(area.Box, true)
	attachFocusBorder(area.Box)

	pasteStatus := newPasteStatus(func() { app.SetFocus(area) })
	var openedPaths []string
	openedDisplay := ""
	resolveCurrentInput := func() (resolvedInputText, error) {
		text := area.GetText()
		if len(openedPaths) > 0 && text == openedDisplay {
			return resolveOpenedFilePaths(page.RawInput, openedPaths)
		}
		return pageInput(page.RawInput, text)
	}
	confirm := func() {
		input, err := resolveCurrentInput()
		if err != nil {
			showInputFileError(pasteStatus, err)
			return
		}
		text := input.Text
		if text == "" && !page.AllowEmpty && strings.TrimSpace(page.EmptyAction) == "" {
			return
		}
		result.Text = text
		result.SourcePath = input.SourcePath
		result.SourcePaths = append([]string(nil), input.SourcePaths...)
		if text == "" && strings.TrimSpace(page.EmptyAction) != "" {
			result.Action = strings.TrimSpace(page.EmptyAction)
		} else {
			result.Action = "apply"
		}
		app.Stop()
	}
	secondary := func() {
		input, err := resolveCurrentInput()
		if err != nil {
			showInputFileError(pasteStatus, err)
			return
		}
		text := input.Text
		if text == "" && !page.AllowEmpty && strings.TrimSpace(page.EmptyAction) == "" {
			return
		}
		result.Text = text
		result.SourcePath = input.SourcePath
		result.SourcePaths = append([]string(nil), input.SourcePaths...)
		result.Action = firstNonEmptyText(page.SecondaryAction, "secondary")
		app.Stop()
	}
	skip := func() {
		result.Text = ""
		result.Action = "skip"
		app.Stop()
	}
	paste := func() {
		runInlinePaste(app, pasteStatus, func(text string) {
			if handler := area.PasteHandler(); handler != nil {
				handler(text, func(p tview.Primitive) { app.SetFocus(p) })
			}
		})
	}
	openFile := func() {
		title := firstNonEmptyText(page.OpenFileTitle, "Open file")
		defaultDir := strings.TrimSpace(page.OpenFileDefaultDir)
		if defaultDir == "" {
			if dir, err := appfs.ApplicationDir(); err == nil {
				defaultDir = dir
			}
		}
		pasteStatus.view.SetTextColor(tview.Styles.SecondaryTextColor)
		pasteStatus.view.SetText("Opening file picker...")
		var selected string
		var selectedPaths []string
		var openErr error
		if !app.Suspend(func() {
			if page.AllowOpenFiles {
				selectedPaths, openErr = selectInputFiles(title, defaultDir)
			} else {
				selected, openErr = selectInputFile(title, defaultDir)
			}
		}) {
			if page.AllowOpenFiles {
				selectedPaths, openErr = selectInputFiles(title, defaultDir)
			} else {
				selected, openErr = selectInputFile(title, defaultDir)
			}
		}
		if errors.Is(openErr, appfs.ErrFileSelectionCancelled) {
			pasteStatus.view.SetText("")
			app.SetFocus(area)
			return
		}
		if openErr != nil {
			pasteStatus.view.SetTextColor(colorMuted)
			pasteStatus.view.SetText("Open failed: " + openErr.Error())
			app.SetFocus(area)
			return
		}
		if page.AllowOpenFiles {
			openedPaths = append([]string(nil), selectedPaths...)
		} else {
			openedPaths = []string{selected}
		}
		openedDisplay = strings.Join(openedPaths, "\n")
		area.SetText(openedDisplay, true)
		pasteStatus.view.SetText("")
		app.SetFocus(area)
	}
	body := newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 4, 0, false)
	}
	areaFrame := clipPrimitive(area)
	body.AddItem(areaFrame, 0, 1, false)
	body.AddItem(pasteStatus.view, 1, 0, false)
	primaryLabel := inputConfirmText(page.ConfirmText, page.SkipWhenEmpty, page.EmptyText, area.GetText())
	primaryShortcut := "Ctrl+R"
	if page.ConfirmOnEnter {
		primaryShortcut = "Enter"
	}
	buttons := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; app.Stop() }, Visible: page.AllowBack},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { result.Nav = NavHome; app.Stop() }, Visible: page.AllowHome},
		buttonSpec{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: paste != nil},
	)
	if strings.TrimSpace(page.SkipText) != "" {
		shortcut := firstNonEmptyText(page.SkipShortcut, "Ctrl+K")
		buttons.buttons = append(buttons.buttons, buttonSpec{
			Label:    page.SkipText,
			Shortcut: shortcut,
			Action:   skip,
			Visible:  true,
		})
	}
	if strings.TrimSpace(page.SecondaryText) != "" {
		buttons.buttons = append(buttons.buttons, buttonSpec{
			Label:    page.SecondaryText,
			Shortcut: firstNonEmptyText(page.SecondaryShortcut, "Ctrl+K"),
			Action:   secondary,
			Visible:  true,
		})
	}
	buttons.buttons = append(buttons.buttons, buttonSpec{
		Label:       ButtonOpenFile,
		Shortcut:    ShortcutOpenFile,
		Action:      openFile,
		Visible:     page.AllowOpenFile,
		Primary:     true,
		LeftPrimary: true,
	})
	buttons.buttons = append(buttons.buttons, buttonSpec{
		Label:    conciseActionLabel(primaryLabel, ButtonApply),
		Shortcut: primaryShortcut,
		Action:   confirm,
		Visible:  true,
		Primary:  true,
	})
	area.SetChangedFunc(func() {
		buttons.setPrimaryLabel(inputConfirmText(page.ConfirmText, page.SkipWhenEmpty, page.EmptyText, area.GetText()))
		if buttons.primaryButton() != nil {
			buttons.primaryButton().Shortcut = primaryShortcut
		}
	})
	addButtonRow(body, buttons)
	hints := append([]string(nil), page.Hints...)
	if strings.TrimSpace(page.SecondaryText) != "" {
		hints = append(hints, fmt.Sprintf("%s uses %s.", firstNonEmptyText(page.SecondaryShortcut, "Ctrl+K"), strings.ToLower(strings.TrimSpace(page.SecondaryText))))
	}
	if page.AllowOpenFile {
		hints = append(hints, fmt.Sprintf("%s opens a system file picker.", ShortcutOpenFile))
	}
	mainHint := "Ctrl+R runs the main action. Enter inserts a new line. Paste (Ctrl+V) reads plain text from the clipboard."
	if page.ConfirmOnEnter {
		mainHint = "Enter uses the main action button. Paste (Ctrl+V) reads plain text from the clipboard."
	}
	addHints(body, append(hints, mainHint))

	root := pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
	setPageRoot(app, root)
	app.SetFocus(areaFrame)
	installInputCapture(app, navCapture(app, page.AllowBack, page.AllowHome, func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, keyBinding{Key: tcell.KeyCtrlV, Action: paste}, keyBinding{Match: func(event *tcell.EventKey) bool {
		return page.AllowOpenFile && shortcutMatchesEvent(ShortcutOpenFile, event)
	}, Action: openFile}, keyBinding{Match: func(event *tcell.EventKey) bool {
		return strings.TrimSpace(page.SkipText) != "" && shortcutMatchesEvent(firstNonEmptyText(page.SkipShortcut, "Ctrl+K"), event)
	}, Action: skip}, keyBinding{Match: func(event *tcell.EventKey) bool {
		return strings.TrimSpace(page.SecondaryText) != "" && shortcutMatchesEvent(firstNonEmptyText(page.SecondaryShortcut, "Ctrl+K"), event)
	}, Action: secondary}, keyBinding{Match: func(event *tcell.EventKey) bool {
		if page.ConfirmOnEnter {
			return event != nil && event.Key() == tcell.KeyEnter
		}
		return shortcutMatchesEvent("Ctrl+R", event)
	}, Action: confirm}))

	if err := runApp(app); err != nil {
		return MultiLineResult{}, err
	}
	if result.SourcePath == "" {
		if input, err := resolveCurrentInput(); err == nil {
			result.SourcePath = input.SourcePath
			result.SourcePaths = append([]string(nil), input.SourcePaths...)
		}
	}
	return result, nil
}

func RunSearchPage(page SearchPage) (SearchResult, error) {
	if len(page.Choices) == 0 {
		return SearchResult{}, fmt.Errorf("missing search choices")
	}

	const pageSize = 10

	app := newApp()
	var result SearchResult
	query := strings.TrimSpace(page.Initial)
	filtered := make([]Choice, 0, len(page.Choices))
	currentPage := 0
	selectedIndex := 0
	resultRowOffset := 0
	var filterSeq atomic.Uint64
	var closed atomic.Bool
	filterCtx, cancelFilter := context.WithCancel(context.Background())
	filterDone := make(chan struct{})
	defer func() {
		closed.Store(true)
		cancelFilter()
		<-filterDone
	}()
	filterReady := true
	stopApp := func() {
		if closed.CompareAndSwap(false, true) {
			app.Stop()
		}
	}

	input := tview.NewInputField().
		SetLabel(strings.TrimSpace(page.Label) + " ").
		SetText(query).
		SetPlaceholder(page.Placeholder).
		SetFieldWidth(-1)
	input.SetBorder(true)
	input.SetTitle(" " + trimColon(page.Title) + " ")
	input.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(input.Box, true)
	attachFocusBorder(input.Box)

	results := tview.NewTable().
		SetBorders(false).
		SetSelectable(false, false)
	results.SetBorder(true)
	results.SetTitle(" Results ")
	results.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(results.Box, false)
	attachFocusBorder(results.Box)

	pageBar := &pageSelectorPrimitive{Box: tview.NewBox()}

	clampSearchPage := func() {
		if len(filtered) == 0 {
			currentPage = 0
			return
		}
		maxPage := (len(filtered) - 1) / pageSize
		if currentPage > maxPage {
			currentPage = maxPage
			resultRowOffset = 0
		}
		if currentPage < 0 {
			currentPage = 0
			resultRowOffset = 0
		}
		start := currentPage * pageSize
		visible := len(filtered) - start
		if visible > pageSize {
			visible = pageSize
		}
		if visible <= 0 {
			selectedIndex = 0
		} else if selectedIndex >= visible {
			selectedIndex = visible - 1
		}
	}
	applyFilter := func() {
		if page.Filter != nil {
			filtered = page.Filter(query, page.Choices)
		} else {
			filtered = defaultChoiceFilter(query, page.Choices)
		}
		filtered = append([]Choice(nil), filtered...)
		clampSearchPage()
	}
	var refresh func()
	var renderSearchResults func()
	selectCurrent := func(index int) {
		absolute := currentPage*pageSize + index
		if absolute < 0 || absolute >= len(filtered) {
			return
		}
		result.Value = filtered[absolute].Value
		result.Query = query
		stopApp()
	}
	confirmCurrent := func() {
		selectCurrent(selectedIndex)
	}
	gotoPage := func(delta int) {
		if len(filtered) == 0 {
			return
		}
		maxPage := (len(filtered) - 1) / pageSize
		currentPage += delta
		if currentPage < 0 {
			currentPage = maxPage
		}
		if currentPage > maxPage {
			currentPage = 0
		}
		selectedIndex = 0
		resultRowOffset = 0
		refresh()
	}
	visibleCount := func() int {
		if len(filtered) == 0 {
			return 0
		}
		start := currentPage * pageSize
		visible := len(filtered) - start
		if visible > pageSize {
			visible = pageSize
		}
		if visible < 0 {
			return 0
		}
		return visible
	}
	selectResultIndex := func(index int, stop bool) {
		if index < 0 || index >= visibleCount() {
			return
		}
		selectedIndex = index
		if refresh != nil {
			refresh()
		}
		app.SetFocus(input)
		if stop {
			selectCurrent(index)
		}
	}
	moveSelection := func(delta int) {
		if len(filtered) == 0 {
			return
		}
		visible := visibleCount()
		if visible <= 0 {
			return
		}
		selectedIndex += delta
		if selectedIndex < 0 {
			gotoPage(-1)
			visible = visibleCount()
			if visible > 0 {
				selectedIndex = visible - 1
			}
			refresh()
			return
		}
		if selectedIndex >= visible {
			gotoPage(1)
			selectedIndex = 0
			refresh()
			return
		}
		refresh()
	}
	scrollCurrentSearchPage := func(delta int) {
		visible := visibleCount()
		if visible <= 0 {
			return
		}
		_, _, _, height := results.GetInnerRect()
		totalRows := visible * 2
		maxOffset := totalRows - height
		if maxOffset < 0 {
			maxOffset = 0
		}
		resultRowOffset += delta * 2
		if resultRowOffset < 0 {
			resultRowOffset = 0
		}
		if resultRowOffset > maxOffset {
			resultRowOffset = maxOffset
		}
		results.SetOffset(resultRowOffset, 0)
	}
	ensureSelectedResultVisible := func() {
		_, _, _, height := results.GetInnerRect()
		resultRowOffset = searchResultOffsetForSelection(resultRowOffset, selectedIndex, visibleCount(), height)
	}
	selectPage := func(pageIndex int) {
		if len(filtered) == 0 {
			return
		}
		maxPage := (len(filtered) - 1) / pageSize
		if pageIndex < 0 || pageIndex > maxPage {
			return
		}
		currentPage = pageIndex
		selectedIndex = 0
		resultRowOffset = 0
		refresh()
		app.SetFocus(input)
	}
	pageBar.onSelect = selectPage
	pasteStatus := newPasteStatus(func() { app.SetFocus(input) })
	paste := func() {
		runInlinePaste(app, pasteStatus, func(text string) {
			if handler := input.PasteHandler(); handler != nil {
				handler(text, func(p tview.Primitive) { app.SetFocus(p) })
			}
		})
	}
	renderSearchResults = func() {
		results.Clear()
		if !filterReady {
			resultRowOffset = 0
			results.SetCell(0, 0, tview.NewTableCell("- Searching").SetTextColor(colorAction).SetSelectable(false))
			results.SetCell(1, 0, tview.NewTableCell("  Filtering choices in the background...").SetTextColor(tview.Styles.SecondaryTextColor).SetSelectable(false))
		} else if len(filtered) == 0 {
			resultRowOffset = 0
			results.SetCell(0, 0, tview.NewTableCell("- No matches").SetTextColor(tview.Styles.PrimaryTextColor).SetSelectable(false))
			results.SetCell(1, 0, tview.NewTableCell("  Edit the search box to search again.").SetTextColor(tview.Styles.SecondaryTextColor).SetSelectable(false))
		} else {
			ensureSelectedResultVisible()
			start := currentPage * pageSize
			end := start + pageSize
			if end > len(filtered) {
				end = len(filtered)
			}
			for i, choice := range filtered[start:end] {
				nameStyle := tview.Styles.PrimaryTextColor
				detailStyle := tview.Styles.SecondaryTextColor
				if i == selectedIndex {
					nameStyle = colorAction
					detailStyle = colorAction
				}
				index := i
				results.SetCell(i*2, 0, tview.NewTableCell(choice.Label).
					SetTextColor(nameStyle).
					SetExpansion(1).
					SetClickedFunc(func() bool {
						selectResultIndex(index, false)
						return true
					}))
				results.SetCell(i*2+1, 0, tview.NewTableCell(indentSecondary(choice.Description)).
					SetTextColor(detailStyle).
					SetExpansion(1).
					SetClickedFunc(func() bool {
						selectResultIndex(index, false)
						return true
					}))
			}
		}
		results.SetOffset(resultRowOffset, 0)
		totalPages := 1
		if len(filtered) > 0 {
			totalPages = (len(filtered)-1)/pageSize + 1
		}
		pageBar.totalPages = totalPages
		pageBar.currentPage = currentPage
		pageBar.matches = len(filtered)
	}
	refresh = func() {
		renderSearchResults()
	}
	type filterRequest struct {
		text string
		seq  uint64
	}
	requests := make(chan filterRequest, 1)
	go func() {
		defer close(filterDone)
		for {
			var request filterRequest
			select {
			case <-filterCtx.Done():
				return
			case request = <-requests:
			}
			timer := time.NewTimer(searchDebounceDelay())
		debounce:
			for {
				select {
				case <-filterCtx.Done():
					timer.Stop()
					return
				case request = <-requests:
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(searchDebounceDelay())
				case <-timer.C:
					break debounce
				}
			}
			var next []Choice
			if page.Filter != nil {
				next = page.Filter(request.text, page.Choices)
			} else {
				next = defaultChoiceFilter(request.text, page.Choices)
			}
			if filterCtx.Err() != nil || filterSeq.Load() != request.seq {
				continue
			}
			next = append([]Choice(nil), next...)
			if !app.QueueUpdateDrawContext(filterCtx, func() {
				if closed.Load() || filterSeq.Load() != request.seq {
					return
				}
				filterReady = true
				filtered = next
				clampSearchPage()
				renderSearchResults()
			}) {
				return
			}
		}
	}()

	input.SetChangedFunc(func(text string) {
		query = text
		currentPage = 0
		selectedIndex = 0
		resultRowOffset = 0
		id := filterSeq.Add(1)
		if len(page.Choices) < 1000 {
			filterReady = true
			applyFilter()
			refresh()
			return
		}
		filterReady = false
		refresh()
		select {
		case <-requests:
		default:
		}
		requests <- filterRequest{text, id}
	})
	input.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			confirmCurrent()
		}
	})
	results.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		switch action {
		case tview.MouseScrollUp:
			scrollCurrentSearchPage(-1)
			return tview.MouseConsumed, nil
		case tview.MouseScrollDown:
			scrollCurrentSearchPage(1)
			return tview.MouseConsumed, nil
		default:
			return action, event
		}
	})

	body := newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 2, 0, false)
	}
	inputFrame := clipPrimitive(input)
	body.AddItem(inputFrame, 3, 0, true)
	body.AddItem(pasteStatus.view, 1, 0, false)
	body.AddItem(results, 0, 1, false)
	body.AddItem(pageBar, 5, 0, false)
	addButtonRow(body, buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; result.Query = query; stopApp() }, Visible: page.AllowBack},
		buttonSpec{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { result.Nav = NavHome; result.Query = query; stopApp() }, Visible: page.AllowHome},
		buttonSpec{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
		buttonSpec{Label: ButtonSelect, Shortcut: ShortcutConfirm, Action: confirmCurrent, Visible: true, Primary: true},
	))
	addHints(body, append(page.Hints, "Up/Down select | Enter confirms | Tab/PageDown next page | Shift+Tab/PageUp previous page | Ctrl+V paste"))

	applyFilter()
	refresh()
	root := pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
	setPageRoot(app, root)
	app.SetFocus(inputFrame)
	forwardToSearchInput := func(event *tcell.EventKey) {
		app.SetFocus(inputFrame)
		if handler := input.InputHandler(); handler != nil {
			handler(event, func(p tview.Primitive) { app.SetFocus(p) })
		}
	}
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				result.Nav = NavBack
				result.Query = query
				stopApp()
				return nil
			}
		case tcell.KeyCtrlO:
			if page.AllowHome {
				result.Nav = NavHome
				result.Query = query
				stopApp()
				return nil
			}
		case tcell.KeyCtrlV:
			paste()
			return nil
		case tcell.KeyRune:
			if event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
				return event
			}
			forwardToSearchInput(event)
			return nil
		case tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyDelete, tcell.KeyLeft, tcell.KeyRight, tcell.KeyHome, tcell.KeyEnd:
			forwardToSearchInput(event)
			return nil
		case tcell.KeyCtrlA, tcell.KeyCtrlE, tcell.KeyCtrlD, tcell.KeyCtrlK, tcell.KeyCtrlU, tcell.KeyCtrlW:
			forwardToSearchInput(event)
			return nil
		case tcell.KeyUp:
			moveSelection(-1)
			return nil
		case tcell.KeyDown:
			moveSelection(1)
			return nil
		case tcell.KeyTab, tcell.KeyPgDn:
			gotoPage(1)
			return nil
		case tcell.KeyBacktab, tcell.KeyPgUp:
			gotoPage(-1)
			return nil
		case tcell.KeyEnter:
			confirmCurrent()
			return nil
		}
		return event
	})

	if err := runApp(app); err != nil {
		return SearchResult{}, err
	}
	return result, nil
}

func RunRowSelectionPage(page RowSelectionPage) (RowSelectionResult, error) {
	if len(page.Rows) == 0 {
		return RowSelectionResult{Selected: append([]bool{}, page.Selected...)}, nil
	}
	app := newApp()
	selected := normalizeSelection(page.Selected, len(page.Rows), true)
	filterFlags := normalizeSelection(page.FilterFlags, len(page.Rows), false)
	order := make([]int, len(page.Rows))
	for i := range order {
		order[i] = i
	}
	groups := rowSelectionGroups(page.Rows, page.GroupLabels)
	sortState := page.Sort
	if sortState.Column < -1 || sortState.Column >= len(page.Columns) {
		sortState = TableSort{Column: -1, Direction: SortAscending}
	}
	if sortState.Column >= 0 && !page.Columns[sortState.Column].Sortable {
		sortState = TableSort{Column: -1, Direction: SortAscending}
	}
	if page.State.Valid && page.State.Sort.Column >= -1 && page.State.Sort.Column < len(page.Columns) {
		sortState = page.State.Sort
		if sortState.Column >= 0 && !page.Columns[sortState.Column].Sortable {
			sortState = TableSort{Column: -1, Direction: SortAscending}
		}
	}
	result := RowSelectionResult{ActionRow: -1}

	baseTable := tview.NewTable().
		SetBorders(false).
		SetSeparator(tview.Borders.Vertical).
		SetBordersColor(colorInactiveText).
		SetSelectable(true, true).
		SetFixed(2, 2).
		SetEvaluateAllRows(false).
		Select(2, 2)
	layout := newRowSelectionLayout(page.Columns)
	baseTable.SetFixed(layout.firstDataRow, rowSelectionFirstDataColumn).Select(layout.firstDataRow, rowSelectionFirstDataColumn)
	table := &rowSelectionTable{Table: baseTable, dividerRow: layout.dividerRow}
	table.SetBorder(true)
	table.SetTitle(" " + tableTitleWithCount(page.Title, countSelectedBools(selected), len(page.Rows)) + " ")
	table.SetTitleAlign(tview.AlignCenter)
	table.SetSelectedStyle(tcell.StyleDefault.Background(colorAction).Foreground(colorActionText).Bold(true))
	setFocusBorder(table.Box, true)
	attachFocusBorder(table.Box)

	controlHeaders := false
	headerColumn := rowSelectionFirstSortableColumn(page.Columns)
	if headerColumn < -1 {
		headerColumn = -1
	}
	if page.State.Valid && page.State.HeaderColumn >= -1 && page.State.HeaderColumn < len(page.Columns) {
		headerColumn = page.State.HeaderColumn
	}
	controlHeaders = page.State.Valid && page.State.ControlHeaders
	captureState := func() RowSelectionState {
		row, column := table.GetSelection()
		rowOffset, columnOffset := table.GetOffset()
		return RowSelectionState{
			Valid:          true,
			SelectedRow:    row,
			SelectedColumn: column,
			RowOffset:      rowOffset,
			ColumnOffset:   columnOffset,
			Sort:           sortState,
			ControlHeaders: controlHeaders,
			HeaderColumn:   headerColumn,
		}
	}
	displayColumn := func(dataColumn int) int {
		return dataColumn + 2
	}
	var selectOriginalRow func(originalRow int, column int)
	sortableDataColumn := func(dataColumn int) bool {
		if dataColumn == -1 {
			return true
		}
		return dataColumn >= 0 && dataColumn < len(page.Columns) && page.Columns[dataColumn].Sortable
	}
	allSelected := func() bool {
		if len(selected) == 0 {
			return false
		}
		for _, ok := range selected {
			if !ok {
				return false
			}
		}
		return true
	}
	var body *buttonFlex
	var pageRoot tview.Primitive
	modalOpen := false
	var modalText *tview.TextView
	var detailModal *detailOverlay
	defer func() { detailModal.Close() }()
	var aliasModalCapture inputCaptureFunc
	var exportScopeCapture inputCaptureFunc
	var copyButtonRow *buttonRowPrimitive
	closeModal := func() {}
	var helpModal *localizedHelpModal
	showInfoModal := func(title string, message string, width int, height int) {
		title = strings.TrimSpace(title)
		if title == "" {
			title = "Details"
		}
		message = strings.TrimSpace(message)
		if message == "" {
			message = "No details are available."
		}
		modalBody := newButtonFlex()
		modalText = textPanel(title, message).SetScrollable(true)
		modalBody.AddItem(modalText, 0, 1, true)
		closeModal = func() {
			modalOpen = false
			modalText = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		addButtonRow(modalBody, closeOnlyModalButtons(nil, true, ButtonOK, "Enter", closeModal, closeModal))
		modalOpen = true
		detailModal.Close()
		detailModal = nil
		aliasModalCapture = nil
		if pageRoot == nil {
			pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
		}
		setPageRoot(app, overlayRootOn(pageRoot, modalBody, width, height))
		app.SetFocus(modalBody)
	}
	updateModeText := func() {
		// Mode is reflected in the single bottom hint row. Keeping a separate
		// status line would duplicate shortcut help and consume another row.
	}
	updateModeText()

	var refresh func()
	table.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil && (action == tview.MouseLeftDown || action == tview.MouseLeftClick) {
			x, y := event.Position()
			row, column := table.CellAt(x, y)
			if row >= 0 && row < layout.firstDataRow {
				controlHeaders = true
				if column <= 1 {
					headerColumn = -1
				} else {
					headerColumn = column - rowSelectionFirstDataColumn
					if headerColumn >= len(page.Columns) {
						headerColumn = len(page.Columns) - 1
					}
				}
				updateModeText()
				refresh()
			} else if row >= layout.firstDataRow {
				controlHeaders = false
				updateModeText()
			}
		}
		return action, event
	})
	sortRows := func() {
		if page.GroupSort && len(groups) > 0 {
			order = order[:0]
			for _, group := range groups {
				if len(group.Rows) == 0 {
					continue
				}
				groupRows := append([]int(nil), group.Rows...)
				sort.SliceStable(groupRows, func(i, j int) bool {
					return compareRowOrder(page.Rows, groupRows[i], groupRows[j], sortState) < 0
				})
				order = append(order, groupRows...)
			}
			return
		}
		sort.SliceStable(order, func(i, j int) bool {
			return compareRowOrder(page.Rows, order[i], order[j], sortState) < 0
		})
	}
	sortRows()
	table.columnWidths = rowSelectionColumnWidths(page.Columns, page.Rows, layout, page.GroupSort)

	buildVisibleRows := func() []rowSelectionDisplayRow {
		out := make([]rowSelectionDisplayRow, 0, len(order)+len(groups))
		if page.GroupSort && len(groups) > 0 {
			orderedByGroup := make(map[string][]int, len(groups))
			rowToGroup := make(map[int]string, len(page.Rows))
			explicitGroups := false
			for _, group := range groups {
				if group.Explicit {
					explicitGroups = true
				}
				if len(group.Rows) == 0 {
					out = append(out, rowSelectionDisplayRow{IsGroup: true, Group: group.Label, OriginalRow: -1})
					continue
				}
				if group.Explicit {
					out = append(out, rowSelectionDisplayRow{IsGroup: true, Group: group.Label, OriginalRow: -1})
				}
				for _, row := range group.Rows {
					rowToGroup[row] = group.Label
					orderedByGroup[group.Label] = append(orderedByGroup[group.Label], row)
				}
				for _, originalRow := range orderedByGroup[group.Label] {
					out = append(out, rowSelectionDisplayRow{OriginalRow: originalRow})
				}
			}
			if explicitGroups {
				return out
			}
			currentGroup := ""
			for _, originalRow := range order {
				group := rowToGroup[originalRow]
				if group != currentGroup {
					currentGroup = group
					out = append(out, rowSelectionDisplayRow{IsGroup: true, Group: group, OriginalRow: -1})
				}
				out = append(out, rowSelectionDisplayRow{OriginalRow: originalRow})
			}
			return out
		}
		for _, originalRow := range order {
			out = append(out, rowSelectionDisplayRow{OriginalRow: originalRow})
		}
		return out
	}
	displayRowsCache := buildVisibleRows()
	displayRowIndexCache := map[int]int{}
	rebuildDisplayRows := func() {
		displayRowsCache = buildVisibleRows()
		displayRowIndexCache = make(map[int]int, len(page.Rows))
		for displayRow, item := range displayRowsCache {
			if item.IsGroup || item.OriginalRow < 0 {
				continue
			}
			displayRowIndexCache[item.OriginalRow] = displayRow
		}
	}
	visibleRows := func() []rowSelectionDisplayRow {
		return displayRowsCache
	}
	rebuildDisplayRows()

	currentOriginalRow := func() int {
		row, _ := table.GetSelection()
		displayRow := row - layout.firstDataRow
		if displayRow < 0 {
			return -1
		}
		displayRows := visibleRows()
		if displayRow >= len(displayRows) {
			return -1
		}
		item := displayRows[displayRow]
		if item.IsGroup || item.OriginalRow < 0 {
			return -1
		}
		return item.OriginalRow
	}
	canViewCurrent := func() bool {
		if controlHeaders {
			return false
		}
		_, column := table.GetSelection()
		if column < 1 {
			return false
		}
		originalRow := currentOriginalRow()
		return originalRow >= 0 && originalRow < len(page.Rows)
	}
	showViewUnavailable := func(message string) {
		showInfoModal(page.Title, message, 58, 10)
	}
	currentHeaderColumn := func() (TableColumn, bool) {
		if !controlHeaders {
			return TableColumn{}, false
		}
		if headerColumn < 0 {
			return TableColumn{
				ID:       "row",
				Header:   "row",
				Sortable: true,
				Help:     "EN: Sequential row number in the current table view. This is not a biological field from the source database; it is a display-order helper used for quick visual navigation, export traceability, and restoring the row order currently on screen.\n中文：当前表格视图中的顺序行号。这不是原始数据库中的生物学字段，而是一个用于快速浏览、导出追踪以及恢复当前屏幕显示顺序的辅助显示列。\n日本語：現在の表ビューにおける連番です。これは元データベース由来の生物学的項目ではなく、素早い視認、エクスポートの追跡、画面上の並び順の復元に使う表示補助列です。",
			}, true
		}
		if headerColumn >= len(page.Columns) {
			return TableColumn{}, false
		}
		return page.Columns[headerColumn], true
	}
	viewCurrentHeader := func() {
		column, ok := currentHeaderColumn()
		if !ok {
			showViewUnavailable("No column header is selected.")
			return
		}
		_ = openColumnReference(column.ID)
	}
	var runActionForRow func(string, int)
	extraActions := append([]Action(nil), page.ExtraActions...)
	if strings.TrimSpace(page.ExtraAction) != "" {
		extraActions = append([]Action{{
			Value:    page.ExtraAction,
			Label:    conciseActionLabel(page.ExtraText, ButtonRunBLAST),
			Shortcut: firstNonEmptyText(page.ExtraShortcut, ShortcutBlast),
		}}, extraActions...)
	}
	orderedExtraActions := append([]Action(nil), extraActions...)
	if len(orderedExtraActions) > 1 {
		nonPrimary := make([]Action, 0, len(orderedExtraActions))
		primary := make([]Action, 0, len(orderedExtraActions))
		for _, extra := range orderedExtraActions {
			if extra.Primary {
				primary = append(primary, extra)
			} else {
				nonPrimary = append(nonPrimary, extra)
			}
		}
		orderedExtraActions = append(nonPrimary, primary...)
	}
	showDetailModal := func(title string, originalRow int, pages []DetailPage) {
		closeModal = func() {
			modalOpen = false
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		copyDetailItem := func() error {
			item := detailModal.CurrentItem()
			text := detailItemCopyValue(item)
			if text == "" || text == "~" {
				showInfoModal(page.Title, "The selected item is empty.", 58, 10)
				return fmt.Errorf("empty detail item")
			}
			if err := writeClipboardText(text); err != nil {
				showInfoModal("Copy failed", err.Error(), 72, 12)
				return err
			}
			return nil
		}
		loadDetailItem := func(ctx context.Context, pageIndex int, itemIndex int) (DetailItem, bool, error) {
			if page.LoadDetail == nil {
				return DetailItem{}, false, nil
			}
			return page.LoadDetail(ctx, originalRow, pageIndex, itemIndex)
		}
		detailAction := strings.TrimSpace(page.DetailAction)
		if detailAction == "" && len(extraActions) > 0 {
			detailAction = strings.TrimSpace(extraActions[0].Value)
		}
		var runDetailBlast func(pageIndex int, itemIndex int)
		if strings.TrimSpace(detailAction) != "" {
			runDetailBlast = func(pageIndex int, itemIndex int) {
				if pageIndex < 0 || pageIndex >= len(pages) || !strings.EqualFold(strings.TrimSpace(pages[pageIndex].Title), "FASTA") {
					return
				}
				runActionForRow(detailAction, originalRow)
			}
		}
		detailModal = newDetailOverlay(app, title, pages, copyDetailItem, loadDetailItem, runDetailBlast, closeModal)
		modalOpen = true
		helpModal = nil
		if pageRoot == nil {
			pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
		}
		setPageRoot(app, overlayRootOn(pageRoot, detailModal.Body(), 118, rowSelectionDetailModalHeight))
		app.SetFocus(detailModal.list)
	}
	viewCurrent := func() {
		if controlHeaders {
			viewCurrentHeader()
			return
		}
		if !canViewCurrent() {
			showViewUnavailable("View is available only when a normal data cell is selected.")
			return
		}
		originalRow := currentOriginalRow()
		if originalRow < 0 || originalRow >= len(page.Rows) {
			showViewUnavailable("No details are available for the current row.")
			return
		}
		detailPages := normalizeDetailPages(page.Columns, page.Rows[originalRow], originalRow+1)
		if len(detailPages) == 0 {
			showViewUnavailable("No details are available for the current row.")
			return
		}
		showDetailModal("Row details", originalRow, detailPages)
	}
	currentCellText := func() (string, bool) {
		if controlHeaders {
			return "", false
		}
		_, column := table.GetSelection()
		if column < 1 {
			return "", false
		}
		originalRow := currentOriginalRow()
		if originalRow < 0 || originalRow >= len(page.Rows) {
			return "", false
		}
		if column == 1 {
			return fmt.Sprintf("%d", originalRow+1), true
		}
		cellIndex := column - rowSelectionFirstDataColumn
		if cellIndex < 0 || cellIndex >= len(page.Rows[originalRow].Cells) {
			return "", false
		}
		return strings.TrimSpace(page.Rows[originalRow].Cells[cellIndex]), true
	}
	copyCurrent := func() {
		text, ok := currentCellText()
		if !ok {
			showInfoModal(page.Title, "Copy is available only when a normal data cell is selected.", 58, 10)
			return
		}
		if text == "" {
			showInfoModal(page.Title, "The selected cell is empty.", 58, 10)
			return
		}
		if err := writeClipboardText(text); err != nil {
			showInfoModal("Copy failed", err.Error(), 72, 12)
			return
		}
	}
	aliasColumnID := strings.TrimSpace(page.AliasColumnID)
	if aliasColumnID == "" {
		aliasColumnID = "label_name"
	}
	currentDataColumn := func() int {
		if controlHeaders {
			return -1
		}
		_, column := table.GetSelection()
		if column < rowSelectionFirstDataColumn {
			return -1
		}
		dataColumn := column - rowSelectionFirstDataColumn
		if dataColumn < 0 || dataColumn >= len(page.Columns) {
			return -1
		}
		return dataColumn
	}
	canAliasCurrent := func() bool {
		if page.LoadAliases == nil || page.ApplyAlias == nil {
			return false
		}
		dataColumn := currentDataColumn()
		if dataColumn < 0 || dataColumn >= len(page.Columns) || !strings.EqualFold(page.Columns[dataColumn].ID, aliasColumnID) {
			return false
		}
		originalRow := currentOriginalRow()
		return originalRow >= 0 && originalRow < len(page.Rows)
	}
	showAliasModal := func() {
		if !canAliasCurrent() {
			showInfoModal(page.Title, "Aliases are available only when a label_name data cell is selected.", 64, 10)
			return
		}
		originalRow := currentOriginalRow()
		choices := page.LoadAliases(originalRow)
		aliases := rowSelectionAliasLabels(choices)
		if len(aliases) == 0 {
			showInfoModal("Aliases", "No alias symbol names are available for this row.", 58, 10)
			return
		}
		list := tview.NewList()
		list.ShowSecondaryText(false)
		list.SetSelectedTextColor(tcell.ColorBlack)
		list.SetSelectedBackgroundColor(tcell.ColorWhite)
		list.SetSelectedFocusOnly(false)
		list.SetBorder(true).SetTitle(" Alias symbol names ").SetTitleAlign(tview.AlignCenter)
		for _, alias := range aliases {
			list.AddItem(alias, "", 0, nil)
		}
		if current := strings.TrimSpace(choices.LabelName); current != "" {
			for i, alias := range aliases {
				if strings.EqualFold(alias, current) {
					list.SetCurrentItem(i)
					break
				}
			}
		}
		selectedAlias := func() string {
			index := list.GetCurrentItem()
			if index < 0 {
				index = 0
			}
			if index >= len(aliases) {
				index = len(aliases) - 1
			}
			if index < 0 || index >= len(aliases) {
				return ""
			}
			return aliases[index]
		}
		closeAliasModal := func() {
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		copyAlias := func() {
			alias := selectedAlias()
			if alias == "" {
				return
			}
			if err := writeClipboardText(alias); err != nil {
				showInfoModal("Copy failed", err.Error(), 72, 12)
			}
		}
		applyAliasLabel := func(alias string) bool {
			alias = strings.TrimSpace(alias)
			if alias == "" || page.ApplyAlias == nil {
				return false
			}
			nextRow, err := page.ApplyAlias(originalRow, alias)
			if err != nil {
				showInfoModal("Aliases", err.Error(), 72, 12)
				return false
			}
			if len(nextRow.Cells) > 0 || len(nextRow.DetailPages) > 0 || strings.TrimSpace(nextRow.Detail) != "" {
				page.Rows[originalRow] = nextRow
			}
			table.columnWidths = rowSelectionColumnWidths(page.Columns, page.Rows, layout, page.GroupSort)
			sortRows()
			rebuildDisplayRows()
			refresh()
			selectOriginalRow(originalRow, displayColumn(currentDataColumn()))
			return true
		}
		setAliasAsLabel := func() {
			if !applyAliasLabel(selectedAlias()) {
				return
			}
			closeAliasModal()
		}
		showCustomAliasInputModal := func() {
			input := newNameInputField(choices.LabelName)
			message := hintView("")
			pasteStatus := newPasteStatus(func() { app.SetFocus(input) })
			closeInputModal := func() {
				modalOpen = false
				modalText = nil
				helpModal = nil
				detailModal.Close()
				detailModal = nil
				aliasModalCapture = nil
				if pageRoot != nil {
					setPageRoot(app, pageRoot)
				}
				app.SetFocus(table)
			}
			confirmInput := func() {
				name := strings.TrimSpace(input.GetText())
				if name == "" {
					message.SetText("Enter a symbol name.")
					return
				}
				if !applyAliasLabel(name) {
					return
				}
				closeInputModal()
			}
			paste := func() {
				runInputFieldPaste(app, input, pasteStatus)
			}
			box := newButtonFlex()
			box.SetBorder(true)
			box.SetTitle(" Rename item symbol name ")
			box.SetTitleAlign(tview.AlignCenter)
			box.AddItem(input, 1, 0, true)
			box.AddItem(message, 1, 0, false)
			box.AddItem(pasteStatus.view, 1, 0, false)
			buttons := modalButtons([]buttonSpec{
				{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeInputModal, Visible: true},
				{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
			}, true, "Rename", ShortcutApply, func(NavAction) {}, confirmInput)
			addButtonRow(box, buttons)
			closeModal = closeInputModal
			modalOpen = true
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = singleLineInputCapture(app, buttons, input)
			if pageRoot == nil {
				pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
			}
			setPageRoot(app, overlayRootOn(pageRoot, box, renameDialogWidth, renameDialogHeight))
			app.SetFocus(input)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Aliases ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Choose an alias symbol name. Copy copies the selected alias; Set as symbol name fixes it as this row's symbol name."), 3, 0, false)
		box.AddItem(list, 0, 1, true)
		addButtonRow(box, buttonRow(
			buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeAliasModal, Visible: true},
			buttonSpec{Label: ButtonCopy, Shortcut: ShortcutCopy, Action: copyAlias, Visible: true},
			buttonSpec{Label: "Rename", Shortcut: "F2", Action: showCustomAliasInputModal, Visible: true},
			buttonSpec{Label: "Set as symbol name", Shortcut: ShortcutApply, Action: setAliasAsLabel, Visible: true, Primary: true},
		))
		closeModal = closeAliasModal
		modalOpen = true
		helpModal = nil
		detailModal.Close()
		detailModal = nil
		aliasModalCapture = func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			if isCopyShortcut(event) {
				copyAlias()
				return nil
			}
			if event.Key() == tcell.KeyF2 {
				showCustomAliasInputModal()
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				closeAliasModal()
				return nil
			case tcell.KeyEnter:
				if event.Modifiers()&tcell.ModCtrl != 0 {
					return nil
				}
				setAliasAsLabel()
				return nil
			}
			if handler := list.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		if pageRoot == nil {
			pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
		}
		overlayHeight := rowSelectionAliasOverlayHeight(len(aliases))
		setPageRoot(app, overlayRootOn(pageRoot, box, 68, overlayHeight))
		app.SetFocus(list)
	}
	headerDisplayColumn := func() int {
		if headerColumn == -1 {
			return 1
		}
		return displayColumn(headerColumn)
	}
	dataColumnFromSelection := func() int {
		row, column := table.GetSelection()
		if row < layout.firstDataRow || column < rowSelectionFirstDataColumn {
			return 0
		}
		dataColumn := column - rowSelectionFirstDataColumn
		if dataColumn < 0 || dataColumn >= len(page.Columns) {
			return 0
		}
		return dataColumn
	}
	keepSelectionVisible := func(row int, column int) {
		if row < layout.firstDataRow {
			row = layout.firstDataRow
		}
		maxRow := len(visibleRows()) + layout.firstDataRow - 1
		if row > maxRow {
			row = maxRow
		}
		if maxRow < layout.firstDataRow {
			return
		}
		if column < 1 {
			column = 1
		}
		lastColumn := len(page.Columns) + 1
		if column > lastColumn {
			column = lastColumn
		}
		table.Select(row, column)
	}
	selectOriginalRow = func(originalRow int, column int) {
		if displayRow, ok := displayRowIndexCache[originalRow]; ok {
			keepSelectionVisible(displayRow+layout.firstDataRow, column)
			return
		}
		keepSelectionVisible(layout.firstDataRow, column)
	}
	setSort := func(column int, direction SortDirection) {
		if !sortableDataColumn(column) {
			return
		}
		original := -1
		selectedColumn := headerDisplayColumn()
		if !controlHeaders {
			original = currentOriginalRow()
			_, selectedColumn = table.GetSelection()
		}
		sortState = TableSort{Column: column, Direction: direction}
		headerColumn = column
		sortRows()
		rebuildDisplayRows()
		refresh()
		if controlHeaders {
			table.Select(0, headerDisplayColumn())
		} else if original >= 0 {
			selectOriginalRow(original, selectedColumn)
		}
	}
	cycleSort := func(column int) {
		if !sortableDataColumn(column) {
			return
		}
		direction := SortAscending
		if sortState.Column == column && sortState.Direction == SortAscending {
			direction = SortDescending
		}
		setSort(column, direction)
	}
	moveHeader := func(delta int) {
		if delta == 0 {
			return
		}
		column := headerColumn
		last := len(page.Columns) - 1
		for {
			column += delta
			if column < -1 {
				column = last
			}
			if column > last {
				column = -1
			}
			if sortableDataColumn(column) {
				headerColumn = column
				table.Select(0, headerDisplayColumn())
				return
			}
		}
	}
	headerSortDirection := func(delta int) {
		if delta < 0 {
			setSort(headerColumn, SortAscending)
			return
		}
		setSort(headerColumn, SortDescending)
	}
	toggleHeaderMode := func() {
		controlHeaders = !controlHeaders
		if controlHeaders {
			headerColumn = dataColumnFromSelection()
			table.Select(0, headerDisplayColumn())
		} else {
			row, column := table.GetSelection()
			if row < layout.firstDataRow {
				row = layout.firstDataRow
			}
			keepSelectionVisible(row, column)
		}
		updateModeText()
		refresh()
	}
	var setSelectionHeader func()
	var updateMarkerRow func(int, int)
	var syncVisibleSelectionMarkers func()
	setSelectionHeader = func() {
		marker := "[ ]"
		markerColor := colorSelectionOff
		if allSelected() {
			marker = "[x]"
			markerColor = colorSelectionOn
		}
		table.SetCell(rowSelectionHeaderRow, 0, paddedTableCell(tview.Escape(marker)).
			SetTextColor(markerColor).
			SetAlign(tview.AlignCenter).
			SetSelectable(false).
			SetClickedFunc(func() bool {
				setAll(selected, !allSelected())
				syncVisibleSelectionMarkers()
				setSelectionHeader()
				return true
			}))
		table.SetTitle(" " + tableTitleWithCount(page.Title, countSelectedBools(selected), len(page.Rows)) + " ")
	}
	syncVisibleSelectionMarkers = func() {
		for displayRow, item := range visibleRows() {
			if item.IsGroup || item.OriginalRow < 0 {
				continue
			}
			updateMarkerRow(displayRow+layout.firstDataRow, item.OriginalRow)
		}
	}
	updateMarkerRow = func(displayRow int, originalRow int) {
		if originalRow < 0 || originalRow >= len(selected) {
			return
		}
		rowMarker := "[ ]"
		rowMarkerColor := colorSelectionOff
		if selected[originalRow] {
			rowMarker = "[x]"
			rowMarkerColor = colorSelectionOn
		}
		rowIndex := originalRow
		table.SetCell(displayRow, 0, paddedTableCell(tview.Escape(rowMarker)).
			SetTextColor(rowMarkerColor).
			SetAlign(tview.AlignCenter).
			SetClickedFunc(func() bool {
				selected[rowIndex] = !selected[rowIndex]
				updateMarkerRow(displayRow, rowIndex)
				setSelectionHeader()
				selectOriginalRow(rowIndex, 2)
				return true
			}))
	}
	refresh = func() {
		table.SetTitle(" " + tableTitleWithCount(page.Title, countSelectedBools(selected), len(page.Rows)) + " ")
		row, column := table.GetSelection()
		if !controlHeaders && row < layout.firstDataRow {
			row = layout.firstDataRow
		}
		if !controlHeaders {
			displayRows := visibleRows()
			for row >= layout.firstDataRow && row <= len(displayRows)+layout.firstDataRow-1 && displayRows[row-layout.firstDataRow].IsGroup {
				row++
			}
			if row > len(displayRows)+layout.firstDataRow-1 {
				row = len(displayRows) + layout.firstDataRow - 1
			}
		}
		table.Clear()
		headerStyle := tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Bold(true)
		sortedHeaderStyle := tcell.StyleDefault.Background(tcell.ColorDarkSlateGray).Foreground(tview.Styles.PrimaryTextColor).Bold(true)
		activeHeaderStyle := tcell.StyleDefault.Background(colorAction).Foreground(colorActionText).Bold(true)
		groupStyle := tcell.StyleDefault.Background(colorPanel).Foreground(colorMuted).Bold(true)
		setSelectionHeader()
		rowHeader := "row"
		if sortState.Column == -1 {
			rowHeader += rowSelectionSortArrow(sortState.Direction)
		}
		rowHeaderCell := paddedTableCell(rowHeader).SetSelectable(controlHeaders).SetClickedFunc(func() bool {
			controlHeaders = true
			headerColumn = -1
			cycleSort(-1)
			return true
		})
		if controlHeaders && headerColumn == -1 {
			rowHeaderCell.SetStyle(activeHeaderStyle).SetSelectedStyle(activeHeaderStyle).SetTransparency(false)
		} else if sortState.Column == -1 {
			rowHeaderCell.SetStyle(sortedHeaderStyle).SetTransparency(false)
		} else {
			rowHeaderCell.SetStyle(headerStyle)
		}
		table.SetCell(rowSelectionHeaderRow, 1, rowHeaderCell)
		if layout.headerTwoLine {
			table.SetCell(1, 0, paddedTableCell("").SetSelectable(false).SetTextColor(colorSelectionOff).SetAlign(tview.AlignCenter))
			table.SetCell(1, 1, paddedTableCell("").SetSelectable(false).SetStyle(headerStyle))
		}
		for i, col := range page.Columns {
			header, subheader := tableHeaderLines(firstNonEmptyText(col.Header, col.ID))
			if sortState.Column == i {
				header += rowSelectionSortArrow(sortState.Direction)
			}
			cell := paddedTableCell(header).SetSelectable(controlHeaders && col.Sortable)
			if col.Sortable {
				columnIndex := i
				cell.SetClickedFunc(func() bool {
					controlHeaders = true
					headerColumn = columnIndex
					cycleSort(columnIndex)
					return true
				})
			}
			if controlHeaders && headerColumn == i {
				cell.SetStyle(activeHeaderStyle).SetSelectedStyle(activeHeaderStyle).SetTransparency(false)
			} else if sortState.Column == i {
				cell.SetStyle(sortedHeaderStyle).SetTransparency(false)
			} else if tableColumnUsesSpecialHeaderStyle(col) {
				cell.SetStyle(tableHeaderStyle(col))
			} else {
				cell.SetStyle(headerStyle)
			}
			table.SetCell(rowSelectionHeaderRow, i+2, cell)
			if layout.headerTwoLine {
				subCell := paddedTableCell(subheader).SetSelectable(false).SetStyle(headerStyle)
				if controlHeaders && headerColumn == i {
					subCell.SetStyle(activeHeaderStyle).SetSelectedStyle(activeHeaderStyle).SetTransparency(false)
				} else if sortState.Column == i {
					subCell.SetStyle(sortedHeaderStyle).SetTransparency(false)
				} else if tableColumnUsesSpecialHeaderStyle(col) {
					subCell.SetStyle(tableHeaderStyle(col))
				}
				table.SetCell(1, i+2, subCell)
			}
		}
		dividerStyle := tcell.StyleDefault.Foreground(colorInactiveText)
		for column := 0; column < len(page.Columns)+2; column++ {
			table.SetCell(layout.dividerRow, column, paddedTableCell("").
				SetAlign(tview.AlignCenter).
				SetSelectable(false).
				SetStyle(dividerStyle))
		}
		displayRows := visibleRows()
		for displayRow, item := range displayRows {
			rowNumber := displayRow + layout.firstDataRow
			if item.IsGroup {
				label := item.Group
				if strings.TrimSpace(label) == "" {
					label = "Search term"
				}
				table.SetCell(rowNumber, 0, paddedTableCell("").SetSelectable(false).SetStyle(groupStyle))
				table.SetCell(rowNumber, 1, paddedTableCell("").SetSelectable(false).SetStyle(groupStyle))
				table.SetCell(rowNumber, 2, paddedTableCell(label).SetAlign(tview.AlignCenter).SetSelectable(false).SetStyle(groupStyle))
				for c := 1; c < len(page.Columns); c++ {
					table.SetCell(rowNumber, c+2, paddedTableCell("").SetSelectable(false).SetStyle(groupStyle))
				}
				continue
			}
			originalRow := item.OriginalRow
			rowData := page.Rows[originalRow]
			updateMarkerRow(rowNumber, originalRow)
			numberCell := paddedTableCell(fmt.Sprintf("%d", originalRow+1)).
				SetTextColor(tview.Styles.PrimaryTextColor).
				SetSelectable(true)
			if originalRow >= 0 && originalRow < len(filterFlags) && filterFlags[originalRow] {
				numberCell.SetTextColor(colorSelectionOff)
			}
			table.SetCell(rowNumber, 1, numberCell)
			for c := range page.Columns {
				value := ""
				if c < len(rowData.Cells) {
					value = rowData.Cells[c]
				}
				cellColor := tableCellColor(page.Columns[c], value)
				if c < len(rowData.CellColors) && rowData.CellColors[c] != tcell.ColorDefault {
					cellColor = rowData.CellColors[c]
				}
				cell := paddedTableCell(value).SetTextColor(cellColor).SetSelectable(true)
				table.SetCell(rowNumber, c+2, cell)
			}
		}
		if controlHeaders {
			table.Select(0, headerDisplayColumn())
			return
		}
		keepSelectionVisible(row, column)
	}
	refresh()
	if page.State.Valid {
		if controlHeaders {
			table.Select(0, headerDisplayColumn())
		} else {
			keepSelectionVisible(page.State.SelectedRow, page.State.SelectedColumn)
		}
		table.SetOffset(page.State.RowOffset, page.State.ColumnOffset)
	}

	generate := func(doneAll bool) {
		result.Selected = append([]bool{}, selected...)
		result.FilterFlags = append([]bool{}, filterFlags...)
		result.GenerateFile = true
		result.Action = ""
		result.DoneAll = doneAll
		result.State = captureState()
		app.Stop()
	}
	showExportScopeModal := func(initialDoneAll bool) {
		if !page.AllowDoneAll {
			generate(false)
			return
		}
		list := tview.NewList()
		list.ShowSecondaryText(true)
		list.SetMainTextColor(tview.Styles.PrimaryTextColor)
		list.SetSecondaryTextColor(tview.Styles.SecondaryTextColor)
		list.SetSelectedTextColor(colorText)
		list.SetSelectedBackgroundColor(tview.Styles.ContrastBackgroundColor)
		list.SetBorder(true)
		list.SetTitle(" Export scope ")
		list.SetTitleAlign(tview.AlignCenter)
		list.AddItem("Current table", "Export selected rows from the current table.", '1', nil)
		list.AddItem("All tables", "Export selected rows from every table.", '2', nil)
		if initialDoneAll {
			list.SetCurrentItem(1)
		}
		closeExportScope := func() {
			modalOpen = false
			modalText = nil
			detailModal.Close()
			detailModal = nil
			helpModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		confirmExportScope := func(doneAll bool) {
			closeExportScope()
			generate(doneAll)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Export ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Choose what to export."), 2, 0, false)
		box.AddItem(list, 0, 1, true)
		list.SetSelectedFunc(func(index int, _ string, _ string, _ rune) {
			confirmExportScope(index == 1)
		})
		buttons := buttonRow(
			buttonSpec{Label: ButtonOK, Shortcut: "Enter", Action: func() { confirmExportScope(list.GetCurrentItem() == 1) }, Visible: true, Primary: true},
			buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeExportScope, Visible: true},
		)
		addButtonRow(box, buttons)
		closeModal = closeExportScope
		modalOpen = true
		modalText = nil
		detailModal.Close()
		detailModal = nil
		helpModal = nil
		aliasModalCapture = nil
		exportScopeCapture = func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				closeExportScope()
				return nil
			case tcell.KeyEnter:
				confirmExportScope(list.GetCurrentItem() == 1)
				return nil
			case tcell.KeyUp:
				list.SetCurrentItem(max(0, list.GetCurrentItem()-1))
				return nil
			case tcell.KeyDown:
				next := list.GetCurrentItem() + 1
				if next > 1 {
					next = 1
				}
				list.SetCurrentItem(next)
				return nil
			case tcell.KeyRune:
				if event.Rune() == '1' {
					list.SetCurrentItem(0)
					return nil
				}
				if event.Rune() == '2' {
					list.SetCurrentItem(1)
					return nil
				}
			}
			if handler := list.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		if pageRoot == nil {
			pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
		}
		setPageRoot(app, overlayRootOn(pageRoot, box, 58, 12))
		app.SetFocus(list)
	}
	requestGenerate := func(initialDoneAll bool) {
		if page.AllowDoneAll {
			showExportScopeModal(initialDoneAll)
			return
		}
		generate(false)
	}
	runActionForRow = func(action string, actionRow int) {
		action = strings.TrimSpace(action)
		if action == "" {
			return
		}
		result.Selected = append([]bool{}, selected...)
		result.FilterFlags = append([]bool{}, filterFlags...)
		result.GenerateFile = false
		result.Action = action
		result.ActionRow = actionRow
		result.DoneAll = false
		result.State = captureState()
		app.Stop()
	}
	requestFilter := func() {
		result.Selected = append([]bool{}, selected...)
		result.FilterFlags = append([]bool{}, filterFlags...)
		result.Action = ""
		result.FilterRequested = true
		result.State = captureState()
		app.Stop()
	}
	toggleCurrent := func() {
		if controlHeaders {
			return
		}
		row, column := table.GetSelection()
		if row < layout.firstDataRow {
			return
		}
		originalRow := currentOriginalRow()
		if originalRow < 0 || originalRow >= len(selected) {
			return
		}
		selected[originalRow] = !selected[originalRow]
		updateMarkerRow(row, originalRow)
		setSelectionHeader()
		table.Select(row, column)
	}
	table.SetSelectedFunc(func(row int, column int) {
		if controlHeaders {
			cycleSort(headerColumn)
			return
		}
		if row > 0 && column == 0 {
			toggleCurrent()
		}
	})

	actions := []buttonSpec{
		{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; result.State = captureState(); app.Stop() }, Visible: page.AllowBack},
		{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { result.Nav = NavHome; result.State = captureState(); app.Stop() }, Visible: page.AllowHome},
		{Label: ButtonCopy, Shortcut: ShortcutCopy, Action: copyCurrent, Visible: true},
		{Label: "Aliases", Shortcut: "Ctrl+L", Action: showAliasModal, Visible: canAliasCurrent()},
		{Label: conciseActionLabel(page.FilterText, ButtonFilter), Shortcut: ShortcutFilter, Action: requestFilter, Visible: true},
	}
	primaryActions := []buttonSpec{}
	for _, extra := range orderedExtraActions {
		extra := extra
		if strings.TrimSpace(extra.Value) == "" {
			continue
		}
		button := buttonSpec{
			Label:    conciseActionLabel(extra.Label, ButtonRunBLAST),
			Shortcut: firstNonEmptyText(extra.Shortcut, ShortcutBlast),
			Action:   func() { runActionForRow(extra.Value, -1) },
			Visible:  true,
			Primary:  extra.Primary,
		}
		if extra.Primary {
			primaryActions = append(primaryActions, button)
			continue
		}
		actions = append(actions, button)
	}
	actions = append(actions, primaryActions...)
	actions = append(actions,
		buttonSpec{Label: conciseActionLabel(page.GenerateText, ButtonExport), Shortcut: ShortcutExport, Action: func() { requestGenerate(false) }, Visible: true, Primary: true},
		buttonSpec{Label: conciseActionLabel(page.ConfirmText, ButtonView), Shortcut: ShortcutConfirm, Action: viewCurrent, Visible: true, Primary: true},
	)

	body = newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 2, 0, false)
	}
	body.AddItem(table, 0, 1, true)
	copyButtonRow = buttonRow(actions...)
	addButtonRow(body, copyButtonRow)
	updateAliasButtonVisibility := func() {
		if copyButtonRow == nil {
			return
		}
		visible := canAliasCurrent()
		for i := range copyButtonRow.buttons {
			if strings.EqualFold(copyButtonRow.buttons[i].Label, "Aliases") && strings.EqualFold(copyButtonRow.buttons[i].Shortcut, "Ctrl+L") {
				copyButtonRow.buttons[i].Visible = visible
			}
		}
	}
	updateAliasButtonVisibility()
	table.SetSelectionChangedFunc(func(row int, column int) {
		updateAliasButtonVisibility()
	})
	shortcutHint := "Ctrl+A select all | F4 clear | Ctrl+F filter | Ctrl+Y copy | Tab headers | Left/Right header | Up/Down sort"
	if page.LoadAliases != nil && page.ApplyAlias != nil {
		shortcutHint = "Ctrl+A select all | F4 clear | Ctrl+F filter | Ctrl+L aliases | Ctrl+Y copy | Tab headers | Left/Right header | Up/Down sort"
	}
	addHints(body, append(page.Hints, shortcutHint))

	pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
	setPageRoot(app, pageRoot)
	app.SetFocus(table)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if modalOpen {
			if exportScopeCapture != nil {
				return exportScopeCapture(event)
			}
			if aliasModalCapture != nil {
				return aliasModalCapture(event)
			}
			if helpModal != nil {
				_ = helpModal.HandleKey(app, event, closeModal)
				return nil
			}
			if detailModal != nil {
				if isCopyShortcut(event) {
					item := detailModal.CurrentItem()
					text := detailItemCopyValue(item)
					if text == "" || text == "~" {
						showInfoModal(page.Title, "The selected item is empty.", 58, 10)
						return nil
					}
					if err := writeClipboardText(text); err != nil {
						showInfoModal("Copy failed", err.Error(), 72, 12)
					}
					return nil
				}
				if shortcutMatchesEvent(ShortcutBlast, event) {
					if detailModal.extra != nil {
						pageIndex, itemIndex := detailModal.CurrentIndexes()
						detailModal.extra(pageIndex, itemIndex)
					}
					return nil
				}
				switch event.Key() {
				case tcell.KeyEscape:
					closeModal()
				case tcell.KeyUp:
					detailModal.list.Move(-1)
				case tcell.KeyDown:
					detailModal.list.Move(1)
				case tcell.KeyLeft:
					detailModal.MovePage(-1)
				case tcell.KeyRight, tcell.KeyTab:
					detailModal.MovePage(1)
				case tcell.KeyBacktab:
					detailModal.MovePage(-1)
				}
				return nil
			}
			switch event.Key() {
			case tcell.KeyEnter, tcell.KeyEscape:
				closeModal()
			case tcell.KeyUp:
				scrollTextView(modalText, -1)
			case tcell.KeyDown:
				scrollTextView(modalText, 1)
			case tcell.KeyPgUp:
				scrollTextView(modalText, -8)
			case tcell.KeyPgDn:
				scrollTextView(modalText, 8)
			}
			return nil
		}
		if selectionKey(event) && app.GetFocus() != table {
			app.SetFocus(table)
		}
		if shortcutMatchesEvent("Ctrl+L", event) && canAliasCurrent() {
			showAliasModal()
			return nil
		}
		for _, extra := range extraActions {
			if shortcutMatchesEvent(firstNonEmptyText(extra.Shortcut, ShortcutBlast), event) {
				runActionForRow(extra.Value, -1)
				return nil
			}
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				result.Nav = NavBack
				result.State = captureState()
				app.Stop()
				return nil
			}
		case tcell.KeyCtrlO:
			if page.AllowHome {
				result.Nav = NavHome
				result.State = captureState()
				app.Stop()
				return nil
			}
		case tcell.KeyCtrlA:
			setAll(selected, true)
			syncVisibleSelectionMarkers()
			setSelectionHeader()
			return nil
		case tcell.KeyCtrlF:
			requestFilter()
			return nil
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			controlHeaders = false
			keepSelectionVisible(layout.firstDataRow, rowSelectionFirstDataColumn)
			table.SetOffset(0, 0)
			updateModeText()
			refresh()
			return nil
		case tcell.KeyTab:
			toggleHeaderMode()
			return nil
		case tcell.KeyCtrlD:
			if page.AllowDoneAll {
				requestGenerate(true)
				return nil
			}
		case tcell.KeyCtrlB:
			if len(extraActions) > 0 {
				runActionForRow(extraActions[0].Value, -1)
				return nil
			}
		case tcell.KeyCtrlG:
			requestGenerate(false)
			return nil
		case tcell.KeyEnter:
			if controlHeaders {
				viewCurrentHeader()
				return nil
			}
			viewCurrent()
			return nil
		case tcell.KeyUp:
			if controlHeaders {
				headerSortDirection(-1)
				return nil
			}
			row, column := table.GetSelection()
			displayRows := visibleRows()
			target := row - 1
			for target >= layout.firstDataRow && target <= len(displayRows)+layout.firstDataRow-1 && displayRows[target-layout.firstDataRow].IsGroup {
				target--
			}
			if target < layout.firstDataRow {
				return nil
			}
			table.Select(target, column)
			return nil
		case tcell.KeyDown:
			if controlHeaders {
				headerSortDirection(1)
				return nil
			}
			row, column := table.GetSelection()
			displayRows := visibleRows()
			target := row + 1
			lastRow := len(displayRows) + layout.firstDataRow - 1
			for target <= lastRow && displayRows[target-layout.firstDataRow].IsGroup {
				target++
			}
			if target > lastRow {
				return nil
			}
			table.Select(target, column)
			return nil
		case tcell.KeyLeft:
			if controlHeaders {
				moveHeader(-1)
				return nil
			}
		case tcell.KeyRight:
			if controlHeaders {
				moveHeader(1)
				return nil
			}
		case tcell.KeyRune:
			if shortcutMatchesEvent(ShortcutClear, event) {
				setAll(selected, false)
				syncVisibleSelectionMarkers()
				setSelectionHeader()
				return nil
			}
			if event.Rune() == ' ' {
				toggleCurrent()
				return nil
			}
		}
		return event
	})

	if err := runApp(app); err != nil {
		return RowSelectionResult{}, err
	}
	if result.Selected == nil {
		result.Selected = append([]bool{}, selected...)
	}
	if result.FilterFlags == nil {
		result.FilterFlags = append([]bool{}, filterFlags...)
	}
	if !result.State.Valid {
		result.State = captureState()
	}
	return result, nil
}

func RunBlastRunSelectionPage(page BlastRunSelectionPage) (BlastRunSelectionResult, error) {
	app := newApp()
	result := BlastRunSelectionResult{ActionRow: -1}
	if len(page.Items) == 0 {
		return result, nil
	}
	initializing := true
	currentRun := 0
	if page.State.Valid {
		currentRun = page.State.CurrentRun
	}
	if currentRun < 0 || currentRun >= len(page.Items) {
		currentRun = 0
	}
	controlMode := 0 // 0 table, 1 headers, 2 list
	if page.State.Valid {
		controlMode = page.State.ControlMode
	}
	if controlMode < 0 || controlMode > 2 {
		controlMode = 0
	}
	selectedByRun := make([][]bool, len(page.Items))
	filterFlagsByRun := make([][]bool, len(page.Items))
	msaFlagsByRun := make([][]bool, len(page.Items))
	for i, item := range page.Items {
		selectedByRun[i] = normalizeSelection(item.Selected, len(item.Rows), true)
		filterFlagsByRun[i] = normalizeSelection(item.FilterFlags, len(item.Rows), false)
		msaFlagsByRun[i] = normalizeSelection(item.MSAFlags, len(item.Rows), false)
	}
	tableStates := make([]BlastRunTableState, len(page.Items))
	if page.State.Valid {
		copy(tableStates, page.State.Tables)
	}
	columnWidthsByRun := make([][]int, len(page.Items))
	for i, item := range page.Items {
		itemLayout := newRowSelectionLayout(item.Columns)
		columnWidthsByRun[i] = rowSelectionColumnWidths(item.Columns, item.Rows, itemLayout, false)
	}
	var updateAliasButtonVisibility func()
	var rebuildActionRow func()
	var setControlMode func(mode int)

	list := newBlastRunSidebar()
	setFocusBorder(list.Box, false)
	attachFocusBorder(list.Box)
	list.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil && (action == tview.MouseLeftDown || action == tview.MouseLeftClick) {
			if setControlMode != nil {
				setControlMode(2)
			}
		}
		return action, event
	})
	if title := strings.TrimSpace(page.SidebarTitle); title != "" {
		list.SetTitle(" " + trimColon(title) + " ")
	}

	tableBase := tview.NewTable().
		SetBorders(false).
		SetSeparator(tview.Borders.Vertical).
		SetBordersColor(colorInactiveText).
		SetSelectable(true, true).
		SetFixed(2, 2).
		SetEvaluateAllRows(false).
		Select(2, 2)
	layout := newRowSelectionLayout(page.Items[currentRun].Columns)
	tableBase.SetFixed(layout.firstDataRow, rowSelectionFirstDataColumn).Select(layout.firstDataRow, rowSelectionFirstDataColumn)
	table := &rowSelectionTable{Table: tableBase, dividerRow: layout.dividerRow}
	table.SetBorder(true)
	tableTitle := firstNonEmptyText(strings.TrimSpace(page.TableTitle), strings.TrimSpace(page.Title))
	table.SetTitle(" " + tableTitleWithCount(tableTitle, countSelectedBools(selectedByRun[currentRun]), len(page.Items[currentRun].Rows)) + " ")
	table.SetTitleAlign(tview.AlignCenter)
	table.SetSelectedStyle(tcell.StyleDefault.Background(colorAction).Foreground(colorActionText).Bold(true))
	setFocusBorder(table.Box, true)
	attachFocusBorder(table.Box)
	emptyView := textPanel(firstNonEmptyText(page.EmptyTitle, "No BLAST results"), firstNonEmptyText(page.EmptyMessage, "No BLAST hits returned for the selected query."))
	emptyView.SetBorder(true)
	emptyView.SetTitle(" " + trimColon(firstNonEmptyText(page.EmptyTitle, "BLAST results")) + " ")
	emptyView.SetTitleAlign(tview.AlignCenter)

	var right tview.Primitive = table
	var left tview.Primitive = list
	var content *tview.Flex
	var body *buttonFlex
	var pageRoot tview.Primitive
	modalOpen := false
	var modalText *tview.TextView
	var helpModal *localizedHelpModal
	var detailModal *detailOverlay
	defer func() { detailModal.Close() }()
	var aliasModalCapture inputCaptureFunc
	var exportScopeCapture inputCaptureFunc
	var actionButtonRow *buttonRowPrimitive
	closeModal := func() {}
	var showInfoModal func(title string, message string, width int, height int)
	treePanelState := page.TreePanel.State
	treePanelState = normalizeCanvasTreePanelConversionState(treePanelState)
	if treePanelState.AlignmentParams == nil {
		treePanelState.AlignmentParams = map[string]string{}
	}
	if treePanelState.TreeParams == nil {
		treePanelState.TreeParams = map[string]string{}
	}
	if treePanelState.AlignmentMethod == "" && len(page.TreePanel.AlignmentMethods) > 0 {
		treePanelState.AlignmentMethod = strings.TrimSpace(page.TreePanel.AlignmentMethods[0].ID)
	}
	if treePanelState.TreeMethod == "" && len(page.TreePanel.TreeMethods) > 0 {
		treePanelState.TreeMethod = strings.TrimSpace(page.TreePanel.TreeMethods[0].ID)
	}
	if treePanelState.DisplayNameSource == "" && len(page.TreePanel.DisplayNameSources) > 0 {
		treePanelState.DisplayNameSource = strings.TrimSpace(page.TreePanel.DisplayNameSources[0].Value)
	}
	page.TreePanel.State = treePanelState
	var treePanel *canvasTreePanelPrimitive
	var refresh func()
	var requestInferenceProgramCheck func()
	applyTreePanelState := func(state CanvasTreePanelState) {
		wasExpanded := treePanelState.Expanded
		previousDisplayNameSource := treePanelState.DisplayNameSource
		previousInferenceProgram := treePanelState.InferenceProgram
		state = normalizeCanvasTreePanelConversionState(state)
		state.EnabledEver = state.EnabledEver || state.Expanded || page.TreePanel.Available
		if state.AlignmentParams == nil {
			state.AlignmentParams = map[string]string{}
		}
		if state.TreeParams == nil {
			state.TreeParams = map[string]string{}
		}
		treePanelState = state
		page.TreePanel.State = state
		if treePanel != nil {
			treePanel.panel.State = state
		}
		if page.ApplyTreeDisplayNameSource != nil && !strings.EqualFold(strings.TrimSpace(previousDisplayNameSource), strings.TrimSpace(state.DisplayNameSource)) {
			if updated := page.ApplyTreeDisplayNameSource(state.DisplayNameSource); len(updated) > 0 {
				page.Items = updated
				if currentRun >= len(page.Items) {
					currentRun = maxInt(0, len(page.Items)-1)
				}
				if refresh != nil {
					refresh()
				}
			}
		}
		opened := !wasExpanded && state.Expanded
		if page.TreePanelChanged != nil {
			page.TreePanelChanged(state, opened)
		}
		if page.TreePanel.OnApply != nil {
			page.TreePanel.OnApply(state)
		}
		if opened && page.TreePanel.OnOpen != nil {
			page.TreePanel.OnOpen(state)
		}
		if state.Expanded && !strings.EqualFold(strings.TrimSpace(previousInferenceProgram), strings.TrimSpace(state.InferenceProgram)) && requestInferenceProgramCheck != nil {
			requestInferenceProgramCheck()
		}
	}
	treeExpanded := func() bool {
		return page.TreePanel.Available && treePanelState.Expanded
	}
	var rebuildContentLayout func()
	var setTreeFocus func(bool)
	editTreeText := func(title string, initial string, commit func(string)) {
		area := tview.NewTextArea().
			SetText(initial, true).
			SetPlaceholder("Paste guide tree text here, or drop/type a text file path.")
		area.SetBorder(true)
		area.SetTitle(" " + trimColon(title) + " ")
		area.SetTitleAlign(tview.AlignCenter)
		setFocusBorder(area.Box, true)
		attachFocusBorder(area.Box)
		areaFrame := clipPrimitive(area)
		pasteStatus := newPasteStatus(func() { app.SetFocus(areaFrame) })
		openedPath := ""
		openedDisplay := ""
		closeInputModal := func() {
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			if treePanelState.Focused && treePanel != nil {
				app.SetFocus(treePanel)
			} else {
				app.SetFocus(table)
			}
		}
		confirmInput := func() {
			if commit == nil {
				closeInputModal()
				return
			}
			var input resolvedInputText
			var err error
			if openedPath != "" && area.GetText() == openedDisplay {
				input, err = resolveOpenedFilePaths(false, []string{openedPath})
			} else {
				input, err = pageInput(false, area.GetText())
			}
			if err != nil {
				showInputFileError(pasteStatus, err)
				return
			}
			commit(strings.TrimSpace(input.Text))
			closeInputModal()
		}
		paste := func() {
			runInlinePaste(app, pasteStatus, func(text string) {
				if handler := area.PasteHandler(); handler != nil {
					handler(text, func(p tview.Primitive) {
						if p != nil {
							app.SetFocus(p)
						}
					})
				}
			})
		}
		openFile := func() {
			defaultDir := ""
			if dir, err := appfs.ApplicationDir(); err == nil {
				defaultDir = dir
			}
			pasteStatus.view.SetTextColor(tview.Styles.SecondaryTextColor)
			pasteStatus.view.SetText("Opening file picker...")
			var selected string
			var openErr error
			if !app.Suspend(func() {
				selected, openErr = selectInputFile(firstNonEmptyText(title, "Open guide tree"), defaultDir)
			}) {
				selected, openErr = selectInputFile(firstNonEmptyText(title, "Open guide tree"), defaultDir)
			}
			if errors.Is(openErr, appfs.ErrFileSelectionCancelled) {
				pasteStatus.view.SetText("")
				app.SetFocus(areaFrame)
				return
			}
			if openErr != nil {
				pasteStatus.view.SetTextColor(colorMuted)
				pasteStatus.view.SetText("Open failed: " + openErr.Error())
				app.SetFocus(areaFrame)
				return
			}
			openedPath = selected
			openedDisplay = selected
			area.SetText(openedDisplay, true)
			pasteStatus.view.SetText("")
			app.SetFocus(areaFrame)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" " + trimColon(title) + " ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Guide tree text is passed to the MEGA runtime as the selected align option value. Dropped or opened text-file paths are read into this field on Apply."), 3, 0, false)
		box.AddItem(areaFrame, 0, 1, true)
		box.AddItem(pasteStatus.view, 1, 0, false)
		buttons := modalButtons([]buttonSpec{
			{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeInputModal, Visible: true},
			{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
			{Label: ButtonOpenFile, Shortcut: ShortcutOpenFile, Action: openFile, Visible: true, Primary: true, LeftPrimary: true},
		}, true, "Apply", "Ctrl+R", func(NavAction) {}, confirmInput)
		addButtonRow(box, buttons)
		addHints(box, []string{"Space/Enter opens the guide tree editor button. Ctrl+R applies this text. Ctrl+F opens a system file picker."})
		closeModal = closeInputModal
		modalOpen = true
		modalText = nil
		helpModal = nil
		detailModal.Close()
		detailModal = nil
		aliasModalCapture = func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			if buttonRowHandlesShortcut(buttons, event) {
				return nil
			}
			if handler := area.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		setPageRoot(app, overlayRootOn(pageRoot, box, 84, 30))
		app.SetFocus(areaFrame)
	}
	var runCanvasTreeActionForRow func(string, int, int)
	treePanel = newCanvasTreePanelPrimitive(page.TreePanel, app, func(state CanvasTreePanelState) {
		applyTreePanelState(state)
	}, func() {
		if setTreeFocus != nil {
			setTreeFocus(true)
		}
		updateAliasButtonVisibility()
		rebuildActionRow()
	}, func() {
		if runCanvasTreeActionForRow != nil {
			runCanvasTreeActionForRow("refresh_tree", currentRun, -1)
		}
	}, editTreeText)
	sortState := TableSort{Column: -1, Direction: SortAscending}
	if page.State.Valid {
		sortState = page.State.Sort
	}
	if sortState.Column < -1 || sortState.Column >= len(page.Items[currentRun].Columns) {
		sortState = TableSort{Column: -1, Direction: SortAscending}
	}
	headerColumn := -1
	if page.State.Valid {
		headerColumn = page.State.HeaderColumn
	}
	if headerColumn < -1 || headerColumn >= len(page.Items[currentRun].Columns) {
		headerColumn = -1
	}
	order := []int{}
	captureCurrentTableState := func() BlastRunTableState {
		row, column := table.GetSelection()
		rowOffset, columnOffset := table.GetOffset()
		return BlastRunTableState{
			Valid:          true,
			SelectedRow:    row,
			SelectedColumn: column,
			RowOffset:      rowOffset,
			ColumnOffset:   columnOffset,
		}
	}
	saveCurrentTableState := func() {
		if currentRun >= 0 && currentRun < len(tableStates) {
			tableStates[currentRun] = captureCurrentTableState()
		}
	}
	captureState := func() BlastRunSelectionState {
		saveCurrentTableState()
		return BlastRunSelectionState{
			Valid:        true,
			CurrentRun:   currentRun,
			ControlMode:  controlMode,
			ListOffset:   list.GetOffset(),
			Sort:         sortState,
			HeaderColumn: headerColumn,
			Tables:       append([]BlastRunTableState(nil), tableStates...),
		}
	}
	captureTreeState := func() CanvasTreePanelState {
		if treePanel != nil {
			return treePanel.currentState()
		}
		return treePanelState
	}
	requestInferenceProgramCheck = func() {
		result.RunIndex = currentRun
		if currentRun >= 0 && currentRun < len(selectedByRun) {
			result.Selected = append([]bool(nil), selectedByRun[currentRun]...)
		}
		result.SelectedByRun = cloneBoolMatrix(selectedByRun)
		result.FilterFlagsByRun = cloneBoolMatrix(filterFlagsByRun)
		result.MSAFlagsByRun = cloneBoolMatrix(msaFlagsByRun)
		result.Action = "tree_program_changed"
		result.State = captureState()
		result.TreePanel = captureTreeState()
		app.Stop()
	}
	setTreeFocus = func(focused bool) {
		state := captureTreeState()
		state.Focused = focused && treeExpanded()
		applyTreePanelState(state)
		if state.Focused {
			controlMode = 0
		}
		if state.Focused && treePanel != nil {
			app.SetFocus(treePanel)
		} else if controlMode == 2 {
			app.SetFocus(list)
		} else {
			app.SetFocus(table)
		}
		if rebuildContentLayout != nil {
			rebuildContentLayout()
		}
	}
	listText := func(item BlastRunItem, index int) string {
		return blastRunSidebarPrimaryLabel(item, index, page.CanvasMode)
	}
	listSecondaryLines := func(item BlastRunItem) []string {
		values := splitSidebarLines(item.AltLabel)
		if len(values) == 0 {
			return nil
		}
		primary := strings.TrimSpace(item.Label)
		if len(values) == 1 && strings.EqualFold(strings.Trim(values[0], "[]"), primary) {
			return nil
		}
		return values
	}
	listWidth := func() int {
		width := len([]rune(" BLAST queries "))
		for i, item := range page.Items {
			values := append([]string{listText(item, i), blastRunSidebarLineCountLabel(selectedByRun, page.Items, i)}, listSecondaryLines(item)...)
			for _, value := range values {
				if n := len([]rune(value)) + 4; n > width {
					width = n
				}
			}
		}
		return maxInt(width, 18)
	}
	refreshList := func() {
		items := make([]blastRunSidebarItem, 0, len(page.Items))
		for i, item := range page.Items {
			items = append(items, blastRunSidebarItem{
				Primary:   listText(item, i),
				Secondary: listSecondaryLines(item),
				Lines:     blastRunSidebarLineCountLabel(selectedByRun, page.Items, i),
			})
		}
		list.SetItems(items)
		list.SetCurrentItem(currentRun)
		if initializing && page.State.Valid && page.State.ListOffset > 0 {
			list.SetOffset(page.State.ListOffset)
		}
	}
	currentItem := func() BlastRunItem {
		return page.Items[currentRun]
	}
	currentRowSelectable := func(originalRow int) bool {
		item := currentItem()
		if originalRow < 0 || originalRow >= len(item.Rows) {
			return false
		}
		row := item.Rows[originalRow]
		if row.SelectableSet {
			return row.Selectable
		}
		return true
	}
	currentRowNumbers := func() []int {
		item := currentItem()
		if len(item.RowNumbers) == len(item.Rows) {
			return item.RowNumbers
		}
		return nil
	}
	currentSelected := func() []bool {
		return selectedByRun[currentRun]
	}
	currentFilterFlags := func() []bool {
		return filterFlagsByRun[currentRun]
	}
	currentMSAFlags := func() []bool {
		return msaFlagsByRun[currentRun]
	}
	table.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil && (action == tview.MouseLeftDown || action == tview.MouseLeftClick) {
			if treePanelState.Focused && treeExpanded() {
				setTreeFocus(false)
			}
			x, y := event.Position()
			row, column := table.CellAt(x, y)
			nextMode := blastRunSelectionControlModeForTableClick(row, layout.firstDataRow)
			if setControlMode != nil {
				setControlMode(nextMode)
			} else {
				controlMode = nextMode
			}
			if nextMode == 1 {
				if column <= 1 {
					headerColumn = -1
				} else {
					headerColumn = column - rowSelectionFirstDataColumn
					if headerColumn >= len(currentItem().Columns) {
						headerColumn = len(currentItem().Columns) - 1
					}
				}
			}
		}
		return action, event
	})
	runCanvasTreeActionForRow = func(action string, runIndex int, actionRow int) {
		action = strings.TrimSpace(action)
		if action == "" {
			return
		}
		if runIndex < 0 || runIndex >= len(page.Items) {
			runIndex = currentRun
		}
		result.RunIndex = runIndex
		result.ActionRow = actionRow
		result.Selected = append([]bool(nil), selectedByRun[runIndex]...)
		result.SelectedByRun = cloneBoolMatrix(selectedByRun)
		result.FilterFlagsByRun = cloneBoolMatrix(filterFlagsByRun)
		result.MSAFlagsByRun = cloneBoolMatrix(msaFlagsByRun)
		result.FilterRequested = false
		result.GenerateFile = false
		result.DoneAll = false
		result.Action = action
		result.State = captureState()
		result.TreePanel = captureTreeState()
		app.Stop()
	}
	toggleTreeTools := func() {
		if !page.TreePanel.Available {
			return
		}
		state := captureTreeState()
		opening := !state.Expanded
		if opening {
			_, _, screenWidth, _ := body.GetRect()
			if !canvasTreePanelCanOpen(screenWidth) {
				showInfoModal("System tree", canvasTreePanelWidthMessage(screenWidth), 72, 10)
				return
			}
		}
		state.Expanded = !state.Expanded
		if !state.Expanded {
			state.Focused = false
		}
		applyTreePanelState(state)
		if opening {
			result.Action = "open_tree_tools"
			result.RunIndex = currentRun
			result.Selected = append([]bool(nil), currentSelected()...)
			result.SelectedByRun = cloneBoolMatrix(selectedByRun)
			result.FilterFlagsByRun = cloneBoolMatrix(filterFlagsByRun)
			result.MSAFlagsByRun = cloneBoolMatrix(msaFlagsByRun)
			result.State = captureState()
			result.TreePanel = captureTreeState()
			app.Stop()
			return
		}
		if state.Expanded {
			setTreeFocus(true)
		} else {
			setTreeFocus(false)
		}
		updateAliasButtonVisibility()
		rebuildActionRow()
	}
	extraActions := append([]Action(nil), page.ExtraActions...)
	if strings.TrimSpace(page.ExtraAction) != "" {
		extraActions = append([]Action{{
			Value:    page.ExtraAction,
			Label:    conciseActionLabel(page.ExtraText, ButtonRunBLAST),
			Shortcut: firstNonEmptyText(page.ExtraShortcut, ShortcutBlast),
		}}, extraActions...)
	}
	orderedExtraActions := append([]Action(nil), extraActions...)
	if len(orderedExtraActions) > 1 {
		nonPrimary := make([]Action, 0, len(orderedExtraActions))
		primary := make([]Action, 0, len(orderedExtraActions))
		for _, extra := range orderedExtraActions {
			if extra.Primary {
				primary = append(primary, extra)
			} else {
				nonPrimary = append(nonPrimary, extra)
			}
		}
		orderedExtraActions = append(nonPrimary, primary...)
	}
	displayColumn := func(dataColumn int) int { return dataColumn + 2 }
	dataColumnFromSelection := func() int {
		row, column := table.GetSelection()
		if row < layout.firstDataRow || column < rowSelectionFirstDataColumn {
			return 0
		}
		item := currentItem()
		dataColumn := column - rowSelectionFirstDataColumn
		if dataColumn < 0 || dataColumn >= len(item.Columns) {
			return 0
		}
		return dataColumn
	}
	sortableDataColumn := func(dataColumn int) bool {
		item := currentItem()
		if dataColumn == -1 {
			return true
		}
		return dataColumn >= 0 && dataColumn < len(item.Columns) && item.Columns[dataColumn].Sortable
	}
	headerDisplayColumn := func() int {
		if headerColumn == -1 {
			return 1
		}
		return displayColumn(headerColumn)
	}
	sortRows := func() {
		item := currentItem()
		order = make([]int, len(item.Rows))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool {
			return compareRowOrder(item.Rows, order[i], order[j], sortState) < 0
		})
	}
	currentOriginalRow := func() int {
		row, _ := table.GetSelection()
		if row < layout.firstDataRow {
			return -1
		}
		idx := row - layout.firstDataRow
		if idx < 0 || idx >= len(order) {
			return -1
		}
		return order[idx]
	}
	showInfoModal = func(title string, message string, width int, height int) {
		modalBody := newButtonFlex()
		modalText = textPanel(title, message).SetScrollable(true)
		modalBody.AddItem(modalText, 0, 1, true)
		closeModal = func() {
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		addButtonRow(modalBody, closeOnlyModalButtons(nil, true, ButtonOK, "Enter", closeModal, closeModal))
		modalOpen = true
		setPageRoot(app, overlayRootOn(pageRoot, modalBody, width, height))
		app.SetFocus(modalBody)
	}
	currentHeaderColumn := func() (TableColumn, bool) {
		if controlMode != 1 {
			return TableColumn{}, false
		}
		if headerColumn < 0 {
			return TableColumn{
				ID:       "row",
				Header:   "row",
				Sortable: true,
				Help:     "EN: Sequential row number in the current table view. This is not a biological field from the source database; it is a display-order helper used for quick visual navigation, export traceability, and restoring the row order currently on screen.\n中文：当前表格视图中的顺序行号。这不是原始数据库中的生物学字段，而是一个用于快速浏览、导出追踪以及恢复当前屏幕显示顺序的辅助显示列。\n日本語：現在の表ビューにおける連番です。これは元データベース由来の生物学的項目ではなく、素早い視認、エクスポートの追跡、画面上の並び順の復元に使う表示補助列です。",
			}, true
		}
		item := currentItem()
		if headerColumn >= len(item.Columns) {
			return TableColumn{}, false
		}
		return item.Columns[headerColumn], true
	}
	viewCurrentHeader := func() {
		column, ok := currentHeaderColumn()
		if !ok {
			showInfoModal(page.Title, "No column header is selected.", 58, 10)
			return
		}
		_ = openColumnReference(column.ID)
	}
	showDetailModal := func(title string, runIndex int, originalRow int, pages []DetailPage) {
		closeModal = func() {
			modalOpen = false
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			if controlMode == 2 {
				app.SetFocus(list)
			} else {
				app.SetFocus(table)
			}
		}
		copyDetailItem := func() error {
			item := detailModal.CurrentItem()
			text := detailItemCopyValue(item)
			if text == "" || text == "~" {
				showInfoModal(page.Title, "The selected item is empty.", 58, 10)
				return fmt.Errorf("empty detail item")
			}
			if err := writeClipboardText(text); err != nil {
				showInfoModal("Copy failed", err.Error(), 72, 12)
				return err
			}
			return nil
		}
		loadDetailItem := func(ctx context.Context, pageIndex int, itemIndex int) (DetailItem, bool, error) {
			if page.LoadDetail == nil {
				return DetailItem{}, false, nil
			}
			return page.LoadDetail(ctx, runIndex, originalRow, pageIndex, itemIndex)
		}
		detailAction := strings.TrimSpace(page.DetailAction)
		if detailAction == "" && len(extraActions) > 0 {
			detailAction = strings.TrimSpace(extraActions[0].Value)
		}
		var runDetailBlast func(pageIndex int, itemIndex int)
		if strings.TrimSpace(detailAction) != "" {
			runDetailBlast = func(pageIndex int, itemIndex int) {
				if pageIndex < 0 || pageIndex >= len(pages) || !strings.EqualFold(strings.TrimSpace(pages[pageIndex].Title), "FASTA") {
					return
				}
				runCanvasTreeActionForRow(detailAction, runIndex, originalRow)
			}
		}
		detailModal = newDetailOverlay(app, title, pages, copyDetailItem, loadDetailItem, runDetailBlast, closeModal)
		modalOpen = true
		helpModal = nil
		setPageRoot(app, overlayRootOn(pageRoot, detailModal.Body(), 118, 34))
		app.SetFocus(detailModal.list)
	}
	allSelected := func() bool {
		selected := currentSelected()
		if len(selected) == 0 {
			return false
		}
		for _, ok := range selected {
			if !ok {
				return false
			}
		}
		return true
	}
	keepSelectionVisible := func(row int, column int) {
		item := currentItem()
		if len(item.Rows) == 0 {
			return
		}
		if row < layout.firstDataRow {
			row = layout.firstDataRow
		}
		maxRow := len(item.Rows) + layout.firstDataRow - 1
		if row > maxRow {
			row = maxRow
		}
		if column < 1 {
			column = 1
		}
		lastColumn := len(item.Columns) + 1
		if column > lastColumn {
			column = lastColumn
		}
		table.Select(row, column)
	}
	modeHint := func() string {
		switch controlMode {
		case 1:
			return "Header control: Left/Right choose sortable headers | Up/Down changes sort | Tab controls query list"
		case 2:
			return "Query list: Up/Down choose query | Tab returns to table"
		default:
			return "Table control: Arrow keys move by cell | Space toggles row | Tab controls headers"
		}
	}
	rebuildContentLayout = func() {
		if content == nil {
			return
		}
		leftColumn := tview.NewFlex().SetDirection(tview.FlexRow)
		leftColumn.AddItem(list, 0, 1, controlMode == 2 && !treePanelState.Focused)
		left = leftColumn
		rebuildBlastRunContentLayout(content, left, right, treePanel, listWidth(), treeExpanded(), treePanelState.Focused, controlMode == 2)
	}
	var setSelectionHeader func()
	var updateMarkerRow func(int, int)
	var syncVisibleSelectionMarkers func()
	setSelectionHeader = func() {
		item := currentItem()
		marker := "[ ]"
		markerColor := colorSelectionOff
		if allSelected() {
			marker = "[x]"
			markerColor = colorSelectionOn
		}
		table.SetCell(rowSelectionHeaderRow, 0, paddedTableCell(tview.Escape(marker)).SetTextColor(markerColor).SetAlign(tview.AlignCenter).SetSelectable(false).SetClickedFunc(func() bool {
			nextValue := !allSelected()
			for i := range currentSelected() {
				currentSelected()[i] = nextValue && currentRowSelectable(i)
				if i < len(currentMSAFlags()) {
					currentMSAFlags()[i] = false
				}
			}
			syncVisibleSelectionMarkers()
			setSelectionHeader()
			refreshList()
			return true
		}))
		table.SetTitle(" " + tableTitleWithCount(tableTitle, countSelectedBools(currentSelected()), len(item.Rows)) + " ")
	}
	syncVisibleSelectionMarkers = func() {
		for displayRow, originalRow := range order {
			updateMarkerRow(displayRow+layout.firstDataRow, originalRow)
		}
	}
	updateMarkerRow = func(displayRow int, originalRow int) {
		if originalRow < 0 || originalRow >= len(currentSelected()) {
			return
		}
		rowMarker := "[ ]"
		rowMarkerColor := colorSelectionOff
		selectable := currentRowSelectable(originalRow)
		if !selectable {
			rowMarker = ""
		} else if currentSelected()[originalRow] {
			rowMarker = "[x]"
			rowMarkerColor = colorSelectionOn
		} else if originalRow < len(currentMSAFlags()) && currentMSAFlags()[originalRow] {
			rowMarkerColor = colorTreeAction
		}
		rowIndex := originalRow
		table.SetCell(displayRow, 0, paddedTableCell(tview.Escape(rowMarker)).SetTextColor(rowMarkerColor).SetAlign(tview.AlignCenter).SetClickedFunc(func() bool {
			if !currentRowSelectable(rowIndex) {
				return true
			}
			currentSelected()[rowIndex] = !currentSelected()[rowIndex]
			if rowIndex < len(currentMSAFlags()) {
				currentMSAFlags()[rowIndex] = false
			}
			updateMarkerRow(displayRow, rowIndex)
			setSelectionHeader()
			refreshList()
			return true
		}))
	}
	refresh = func() {
		item := currentItem()
		layout = newRowSelectionLayout(item.Columns)
		table.dividerRow = layout.dividerRow
		if currentRun >= 0 && currentRun < len(columnWidthsByRun) {
			table.columnWidths = columnWidthsByRun[currentRun]
		}
		table.SetFixed(layout.firstDataRow, rowSelectionFirstDataColumn)
		refreshList()
		if len(item.Rows) == 0 {
			right = emptyView
		} else {
			right = table
			table.SetTitle(" " + tableTitleWithCount(tableTitle, countSelectedBools(currentSelected()), len(item.Rows)) + " ")
			sortRows()
			table.Clear()
			headerStyle := tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Bold(true)
			sortedHeaderStyle := tcell.StyleDefault.Background(tcell.ColorDarkSlateGray).Foreground(tview.Styles.PrimaryTextColor).Bold(true)
			activeHeaderStyle := tcell.StyleDefault.Background(colorAction).Foreground(colorActionText).Bold(true)
			setSelectionHeader()
			rowHeader := "row"
			if sortState.Column == -1 {
				rowHeader += rowSelectionSortArrow(sortState.Direction)
			}
			rowHeaderCell := paddedTableCell(rowHeader).SetSelectable(controlMode == 1).SetClickedFunc(func() bool {
				controlMode = 1
				if sortState.Column == -1 && sortState.Direction == SortAscending {
					sortState.Direction = SortDescending
				} else {
					sortState = TableSort{Column: -1, Direction: SortAscending}
				}
				headerColumn = -1
				refresh()
				return true
			})
			if controlMode == 1 && headerColumn == -1 {
				rowHeaderCell.SetStyle(activeHeaderStyle).SetSelectedStyle(activeHeaderStyle).SetTransparency(false)
			} else if sortState.Column == -1 {
				rowHeaderCell.SetStyle(sortedHeaderStyle).SetTransparency(false)
			} else {
				rowHeaderCell.SetStyle(headerStyle)
			}
			table.SetCell(rowSelectionHeaderRow, 1, rowHeaderCell)
			if layout.headerTwoLine {
				table.SetCell(1, 0, paddedTableCell("").SetTextColor(colorSelectionOff).SetAlign(tview.AlignCenter).SetSelectable(false))
				table.SetCell(1, 1, paddedTableCell("").SetStyle(headerStyle).SetSelectable(false))
			}
			for i, col := range item.Columns {
				header, subheader := tableHeaderLines(firstNonEmptyText(col.Header, col.ID))
				if sortState.Column == i {
					header += rowSelectionSortArrow(sortState.Direction)
				}
				columnIndex := i
				cell := paddedTableCell(header).SetSelectable(controlMode == 1 && col.Sortable)
				if col.Sortable {
					cell.SetClickedFunc(func() bool {
						controlMode = 1
						direction := SortAscending
						if sortState.Column == columnIndex && sortState.Direction == SortAscending {
							direction = SortDescending
						}
						sortState = TableSort{Column: columnIndex, Direction: direction}
						headerColumn = columnIndex
						refresh()
						return true
					})
				}
				if controlMode == 1 && headerColumn == i {
					cell.SetStyle(activeHeaderStyle).SetSelectedStyle(activeHeaderStyle).SetTransparency(false)
				} else if sortState.Column == i {
					cell.SetStyle(sortedHeaderStyle).SetTransparency(false)
				} else if tableColumnUsesSpecialHeaderStyle(col) {
					cell.SetStyle(tableHeaderStyle(col))
				} else {
					cell.SetStyle(headerStyle)
				}
				table.SetCell(rowSelectionHeaderRow, i+2, cell)
				if layout.headerTwoLine {
					subCell := paddedTableCell(subheader).SetSelectable(false).SetStyle(headerStyle)
					if controlMode == 1 && headerColumn == i {
						subCell.SetStyle(activeHeaderStyle).SetSelectedStyle(activeHeaderStyle).SetTransparency(false)
					} else if sortState.Column == i {
						subCell.SetStyle(sortedHeaderStyle).SetTransparency(false)
					} else if tableColumnUsesSpecialHeaderStyle(col) {
						subCell.SetStyle(tableHeaderStyle(col))
					}
					table.SetCell(1, i+2, subCell)
				}
			}
			dividerStyle := tcell.StyleDefault.Foreground(colorInactiveText)
			for column := 0; column < len(item.Columns)+2; column++ {
				table.SetCell(layout.dividerRow, column, paddedTableCell("").SetAlign(tview.AlignCenter).SetSelectable(false).SetStyle(dividerStyle))
			}
			for displayRow, originalRow := range order {
				rowNumber := displayRow + layout.firstDataRow
				rowData := item.Rows[originalRow]
				updateMarkerRow(rowNumber, originalRow)
				rowNumbers := currentRowNumbers()
				displayNumber := originalRow + 1
				if originalRow >= 0 && originalRow < len(rowNumbers) && rowNumbers[originalRow] != 0 {
					displayNumber = rowNumbers[originalRow]
				}
				numberCell := paddedTableCell(fmt.Sprintf("%d", displayNumber)).SetTextColor(tview.Styles.PrimaryTextColor).SetSelectable(true)
				if originalRow >= 0 && originalRow < len(currentFilterFlags()) && currentFilterFlags()[originalRow] {
					numberCell.SetTextColor(colorSelectionOff)
				}
				table.SetCell(rowNumber, 1, numberCell)
				for c := range item.Columns {
					value := ""
					if c < len(rowData.Cells) {
						value = rowData.Cells[c]
					}
					cellColor := tableCellColor(item.Columns[c], value)
					if c < len(rowData.CellColors) && rowData.CellColors[c] != tcell.ColorDefault {
						cellColor = rowData.CellColors[c]
					}
					table.SetCell(rowNumber, c+2, paddedTableCell(value).SetTextColor(cellColor).SetSelectable(true))
				}
			}
			if controlMode == 1 {
				table.Select(0, headerDisplayColumn())
			} else {
				state := BlastRunTableState{}
				if initializing {
					state = tableStates[currentRun]
				}
				row, column := table.GetSelection()
				if state.Valid {
					row = state.SelectedRow
					column = state.SelectedColumn
				}
				keepSelectionVisible(row, column)
				if state.Valid {
					table.SetOffset(state.RowOffset, state.ColumnOffset)
				}
			}
		}
		rebuildContentLayout()
	}
	if page.SetExternalSelectionUpdater != nil {
		applyExternalSelection := func(updatedSelected [][]bool, updatedMSAFlags [][]bool) {
			if len(updatedSelected) == 0 && len(updatedMSAFlags) == 0 {
				return
			}
			saveCurrentTableState()
			for i, item := range page.Items {
				if i < len(updatedSelected) && len(updatedSelected[i]) == len(item.Rows) {
					selectedByRun[i] = append([]bool(nil), updatedSelected[i]...)
					page.Items[i].Selected = append([]bool(nil), updatedSelected[i]...)
				}
				if i < len(updatedMSAFlags) && len(updatedMSAFlags[i]) == len(item.Rows) {
					msaFlagsByRun[i] = append([]bool(nil), updatedMSAFlags[i]...)
					page.Items[i].MSAFlags = append([]bool(nil), updatedMSAFlags[i]...)
				}
			}
			refresh()
			if updateAliasButtonVisibility != nil {
				updateAliasButtonVisibility()
			}
			if rebuildActionRow != nil {
				rebuildActionRow()
			}
			if page.ExternalSelectionApplied != nil {
				page.ExternalSelectionApplied(cloneBoolMatrix(selectedByRun), cloneBoolMatrix(msaFlagsByRun))
			}
		}
		page.SetExternalSelectionUpdater(func(selected [][]bool, msaFlags [][]bool) {
			_ = app.QueueUpdateDraw(func() {
				applyExternalSelection(selected, msaFlags)
			})
		})
		defer page.SetExternalSelectionUpdater(nil)
	}
	if page.SetExternalRefreshUpdater != nil {
		externalRefreshOpen := false
		externalRefreshText := (*tview.TextView)(nil)
		closeExternalRefresh := func() {
			if !externalRefreshOpen {
				return
			}
			externalRefreshOpen = false
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			externalRefreshText = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			if treePanelState.Focused && treePanel != nil {
				app.SetFocus(treePanel)
			} else if controlMode == 2 {
				app.SetFocus(list)
			} else {
				app.SetFocus(table)
			}
		}
		showExternalRefresh := func(message string) {
			message = strings.TrimSpace(message)
			if message == "" {
				message = "Refreshing tree and MSA..."
			}
			if externalRefreshOpen && externalRefreshText != nil {
				externalRefreshText.SetText(message)
				return
			}
			modalBody := newButtonFlex()
			modalBody.SetBorder(true)
			modalBody.SetTitle(" Refreshing system tree ")
			modalBody.SetTitleAlign(tview.AlignCenter)
			setFocusBorder(modalBody.Box, true)
			attachFocusBorder(modalBody.Box)
			externalRefreshText = tview.NewTextView().
				SetDynamicColors(true).
				SetWrap(true).
				SetTextColor(tview.Styles.PrimaryTextColor)
			externalRefreshText.SetText(message)
			modalBody.AddItem(textBlock("Updating the shared PHgo, MSA, and tree state."), 2, 0, false)
			modalBody.AddItem(externalRefreshText, 0, 1, true)
			closeModal = func() {}
			modalOpen = true
			modalText = externalRefreshText
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			externalRefreshOpen = true
			setPageRoot(app, overlayRootOn(pageRoot, modalBody, 90, 14))
			app.SetFocus(modalBody)
		}
		page.SetExternalRefreshUpdater(func(refreshing bool, message string) {
			_ = app.QueueUpdateDraw(func() {
				if refreshing {
					showExternalRefresh(message)
					return
				}
				closeExternalRefresh()
			})
		})
		defer page.SetExternalRefreshUpdater(nil)
	}
	setCurrentRun := func(index int) {
		if index < 0 || index >= len(page.Items) {
			return
		}
		if index != currentRun {
			saveCurrentTableState()
			currentRun = index
			if sortState.Column < -1 || sortState.Column >= len(page.Items[currentRun].Columns) {
				sortState = TableSort{Column: -1, Direction: SortAscending}
			}
			if headerColumn < -1 || headerColumn >= len(page.Items[currentRun].Columns) {
				headerColumn = -1
			}
			refresh()
			if updateAliasButtonVisibility != nil {
				updateAliasButtonVisibility()
			}
		} else {
			list.SetCurrentItem(currentRun)
		}
		if controlMode == 2 {
			app.SetFocus(list)
		}
		if treePanel != nil {
			treePanel.panel = page.TreePanel
			treePanel.panel.State = treePanelState
			if !treeExpanded() {
				treePanel.panel.State.Focused = false
			}
		}
		rebuildContentLayout()
	}
	list.SetChangedFunc(setCurrentRun)
	generate := func(doneAll bool) {
		result.RunIndex = currentRun
		result.Selected = append([]bool(nil), currentSelected()...)
		result.SelectedByRun = cloneBoolMatrix(selectedByRun)
		result.FilterFlagsByRun = cloneBoolMatrix(filterFlagsByRun)
		result.MSAFlagsByRun = cloneBoolMatrix(msaFlagsByRun)
		result.GenerateFile = !doneAll
		result.DoneAll = doneAll
		result.State = captureState()
		result.TreePanel = captureTreeState()
		app.Stop()
	}
	showExportScopeModal := func(initialDoneAll bool) {
		if !blastRunSelectionShowsExportScope(page) {
			generate(false)
			return
		}
		list := tview.NewList()
		list.ShowSecondaryText(true)
		list.SetMainTextColor(tview.Styles.PrimaryTextColor)
		list.SetSecondaryTextColor(tview.Styles.SecondaryTextColor)
		list.SetSelectedTextColor(colorText)
		list.SetSelectedBackgroundColor(tview.Styles.ContrastBackgroundColor)
		list.SetBorder(true)
		list.SetTitle(" Export scope ")
		list.SetTitleAlign(tview.AlignCenter)
		list.AddItem("Current table", "Export selected rows from the currently shown query table.", '1', nil)
		list.AddItem("All tables", "Export selected rows from every query table.", '2', nil)
		if initialDoneAll {
			list.SetCurrentItem(1)
		}
		closeExportScope := func() {
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		confirmExportScope := func(doneAll bool) {
			closeExportScope()
			generate(doneAll)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Export ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Choose what to export."), 2, 0, false)
		box.AddItem(list, 0, 1, true)
		list.SetSelectedFunc(func(index int, _ string, _ string, _ rune) {
			confirmExportScope(index == 1)
		})
		buttons := buttonRow(
			buttonSpec{Label: ButtonOK, Shortcut: "Enter", Action: func() { confirmExportScope(list.GetCurrentItem() == 1) }, Visible: true, Primary: true},
			buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeExportScope, Visible: true},
		)
		addButtonRow(box, buttons)
		closeModal = closeExportScope
		modalOpen = true
		modalText = nil
		helpModal = nil
		detailModal.Close()
		detailModal = nil
		aliasModalCapture = nil
		exportScopeCapture = func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				closeExportScope()
				return nil
			case tcell.KeyEnter:
				confirmExportScope(list.GetCurrentItem() == 1)
				return nil
			case tcell.KeyUp:
				list.SetCurrentItem(max(0, list.GetCurrentItem()-1))
				return nil
			case tcell.KeyDown:
				next := list.GetCurrentItem() + 1
				if next > 1 {
					next = 1
				}
				list.SetCurrentItem(next)
				return nil
			case tcell.KeyRune:
				if event.Rune() == '1' {
					list.SetCurrentItem(0)
					return nil
				}
				if event.Rune() == '2' {
					list.SetCurrentItem(1)
					return nil
				}
			}
			if handler := list.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		if pageRoot == nil {
			pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
		}
		setPageRoot(app, overlayRootOn(pageRoot, box, 62, 12))
		app.SetFocus(list)
	}
	requestGenerate := func(initialDoneAll bool) {
		if blastRunSelectionShowsExportScope(page) {
			showExportScopeModal(initialDoneAll)
			return
		}
		generate(false)
	}
	requestFilter := func() {
		result.RunIndex = currentRun
		result.Selected = append([]bool(nil), currentSelected()...)
		result.SelectedByRun = cloneBoolMatrix(selectedByRun)
		result.FilterFlagsByRun = cloneBoolMatrix(filterFlagsByRun)
		result.MSAFlagsByRun = cloneBoolMatrix(msaFlagsByRun)
		result.FilterRequested = true
		result.State = captureState()
		result.TreePanel = captureTreeState()
		app.Stop()
	}
	viewCurrent := func() {
		if controlMode == 1 {
			viewCurrentHeader()
			return
		}
		if len(currentItem().Rows) == 0 {
			showInfoModal("No BLAST results", "No BLAST hits returned for the selected query.", 64, 10)
			return
		}
		originalRow := currentOriginalRow()
		if originalRow < 0 || originalRow >= len(currentItem().Rows) {
			showInfoModal("Row details", "No details are available for the current row.", 64, 10)
			return
		}
		detailPages := normalizeDetailPages(currentItem().Columns, currentItem().Rows[originalRow], originalRow+1)
		if len(detailPages) == 0 {
			showInfoModal("Row details", "No details are available for the current row.", 64, 10)
			return
		}
		showDetailModal("Row details", currentRun, originalRow, detailPages)
	}
	toggleCurrent := func() {
		if controlMode != 0 || len(currentItem().Rows) == 0 {
			return
		}
		originalRow := currentOriginalRow()
		if originalRow >= 0 && originalRow < len(currentSelected()) && currentRowSelectable(originalRow) {
			row, _ := table.GetSelection()
			currentSelected()[originalRow] = !currentSelected()[originalRow]
			if originalRow < len(currentMSAFlags()) {
				currentMSAFlags()[originalRow] = false
			}
			updateMarkerRow(row, originalRow)
			setSelectionHeader()
			refreshList()
		}
	}
	copyCurrent := func() {
		if controlMode != 0 || len(currentItem().Rows) == 0 {
			showInfoModal(page.Title, "Copy is available only when a normal data cell is selected.", 58, 10)
			return
		}
		_, column := table.GetSelection()
		originalRow := currentOriginalRow()
		if originalRow < 0 || originalRow >= len(currentItem().Rows) || column < 1 {
			showInfoModal(page.Title, "Copy is available only when a normal data cell is selected.", 58, 10)
			return
		}
		text := ""
		if column == 1 {
			rowNumbers := currentRowNumbers()
			value := originalRow + 1
			if originalRow >= 0 && originalRow < len(rowNumbers) && rowNumbers[originalRow] != 0 {
				value = rowNumbers[originalRow]
			}
			text = fmt.Sprintf("%d", value)
		} else {
			cellIndex := column - rowSelectionFirstDataColumn
			if cellIndex >= 0 && cellIndex < len(currentItem().Rows[originalRow].Cells) {
				text = strings.TrimSpace(currentItem().Rows[originalRow].Cells[cellIndex])
			}
		}
		if text == "" {
			showInfoModal(page.Title, "The selected cell is empty.", 58, 10)
			return
		}
		if err := writeClipboardText(text); err != nil {
			showInfoModal("Copy failed", err.Error(), 72, 12)
		}
	}
	aliasColumnID := strings.TrimSpace(page.AliasColumnID)
	if aliasColumnID == "" {
		aliasColumnID = "label_name"
	}
	currentDataColumn := func() int {
		if controlMode != 0 {
			return -1
		}
		_, column := table.GetSelection()
		if column < rowSelectionFirstDataColumn {
			return -1
		}
		item := currentItem()
		dataColumn := column - rowSelectionFirstDataColumn
		if dataColumn < 0 || dataColumn >= len(item.Columns) {
			return -1
		}
		return dataColumn
	}
	canAliasCurrent := func() bool {
		if page.LoadAliases == nil || page.ApplyAlias == nil {
			return false
		}
		dataColumn := currentDataColumn()
		item := currentItem()
		if dataColumn < 0 || dataColumn >= len(item.Columns) || !strings.EqualFold(item.Columns[dataColumn].ID, aliasColumnID) {
			return false
		}
		originalRow := currentOriginalRow()
		return currentRun >= 0 && currentRun < len(page.Items) && originalRow >= 0 && originalRow < len(item.Rows)
	}
	canRenameCurrent := func() bool {
		dataColumn := currentDataColumn()
		item := currentItem()
		if dataColumn < 0 || dataColumn >= len(item.Columns) {
			return false
		}
		if strings.EqualFold(item.Columns[dataColumn].ID, aliasColumnID) {
			return canAliasCurrent()
		}
		if page.ApplyCellEdit == nil {
			return false
		}
		if !strings.EqualFold(strings.TrimSpace(item.Columns[dataColumn].ID), "display_name") {
			return false
		}
		originalRow := currentOriginalRow()
		return currentRun >= 0 && currentRun < len(page.Items) && originalRow >= 0 && originalRow < len(item.Rows)
	}
	selectOriginalRow := func(originalRow int, column int) {
		displayRow := layout.firstDataRow
		for i, rowIndex := range order {
			if rowIndex == originalRow {
				displayRow = i + layout.firstDataRow
				break
			}
		}
		keepSelectionVisible(displayRow, column)
	}
	showAliasModal := func() {
		if !canAliasCurrent() {
			showInfoModal(page.Title, "Aliases are available only when a label_name data cell is selected.", 64, 10)
			return
		}
		runIndex := currentRun
		originalRow := currentOriginalRow()
		choices := page.LoadAliases(runIndex, originalRow)
		aliases := rowSelectionAliasLabels(choices)
		if len(aliases) == 0 {
			showInfoModal("Aliases", "No alias symbol names are available for this row.", 58, 10)
			return
		}
		list := tview.NewList()
		list.ShowSecondaryText(false)
		list.SetSelectedTextColor(tcell.ColorBlack)
		list.SetSelectedBackgroundColor(tcell.ColorWhite)
		list.SetSelectedFocusOnly(false)
		list.SetBorder(true).SetTitle(" Alias symbol names ").SetTitleAlign(tview.AlignCenter)
		for _, alias := range aliases {
			list.AddItem(alias, "", 0, nil)
		}
		if current := strings.TrimSpace(choices.LabelName); current != "" {
			for i, alias := range aliases {
				if strings.EqualFold(alias, current) {
					list.SetCurrentItem(i)
					break
				}
			}
		}
		selectedAlias := func() string {
			index := list.GetCurrentItem()
			if index < 0 {
				index = 0
			}
			if index >= len(aliases) {
				index = len(aliases) - 1
			}
			if index < 0 || index >= len(aliases) {
				return ""
			}
			return aliases[index]
		}
		closeAliasModal := func() {
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		copyAlias := func() {
			alias := selectedAlias()
			if alias == "" {
				return
			}
			if err := writeClipboardText(alias); err != nil {
				showInfoModal("Copy failed", err.Error(), 72, 12)
			}
		}
		applyAliasLabel := func(alias string) bool {
			alias = strings.TrimSpace(alias)
			if alias == "" || page.ApplyAlias == nil {
				return false
			}
			nextRow, err := page.ApplyAlias(runIndex, originalRow, alias)
			if err != nil {
				showInfoModal("Aliases", err.Error(), 72, 12)
				return false
			}
			if runIndex >= 0 && runIndex < len(page.Items) && originalRow >= 0 && originalRow < len(page.Items[runIndex].Rows) {
				if len(nextRow.Cells) > 0 || len(nextRow.DetailPages) > 0 || strings.TrimSpace(nextRow.Detail) != "" {
					page.Items[runIndex].Rows[originalRow] = nextRow
				}
				itemLayout := newRowSelectionLayout(page.Items[runIndex].Columns)
				columnWidthsByRun[runIndex] = rowSelectionColumnWidths(page.Items[runIndex].Columns, page.Items[runIndex].Rows, itemLayout, false)
			}
			if currentRun == runIndex {
				sortRows()
				refresh()
				selectOriginalRow(originalRow, displayColumn(currentDataColumn()))
				if updateAliasButtonVisibility != nil {
					updateAliasButtonVisibility()
				}
			}
			return true
		}
		setAliasAsLabel := func() {
			if !applyAliasLabel(selectedAlias()) {
				return
			}
			closeAliasModal()
		}
		showCustomAliasInputModal := func() {
			input := newNameInputField(choices.LabelName)
			message := hintView("")
			pasteStatus := newPasteStatus(func() { app.SetFocus(input) })
			closeInputModal := func() {
				modalOpen = false
				modalText = nil
				helpModal = nil
				detailModal.Close()
				detailModal = nil
				aliasModalCapture = nil
				exportScopeCapture = nil
				if pageRoot != nil {
					setPageRoot(app, pageRoot)
				}
				app.SetFocus(table)
			}
			confirmInput := func() {
				name := strings.TrimSpace(input.GetText())
				if name == "" {
					message.SetText("Enter a symbol name.")
					return
				}
				if !applyAliasLabel(name) {
					return
				}
				closeInputModal()
			}
			paste := func() {
				runInputFieldPaste(app, input, pasteStatus)
			}
			box := newButtonFlex()
			box.SetBorder(true)
			box.SetTitle(" Rename item symbol name ")
			box.SetTitleAlign(tview.AlignCenter)
			box.AddItem(input, 1, 0, true)
			box.AddItem(message, 1, 0, false)
			box.AddItem(pasteStatus.view, 1, 0, false)
			buttons := modalButtons([]buttonSpec{
				{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeInputModal, Visible: true},
				{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
			}, true, "Rename", ShortcutApply, func(NavAction) {}, confirmInput)
			addButtonRow(box, buttons)
			closeModal = closeInputModal
			modalOpen = true
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = singleLineInputCapture(app, buttons, input)
			setPageRoot(app, overlayRootOn(pageRoot, box, renameDialogWidth, renameDialogHeight))
			app.SetFocus(input)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Aliases ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Choose an alias symbol name. Copy copies the selected alias; Set as symbol name fixes it as this row's symbol name."), 3, 0, false)
		box.AddItem(list, 0, 1, true)
		addButtonRow(box, buttonRow(
			buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeAliasModal, Visible: true},
			buttonSpec{Label: ButtonCopy, Shortcut: ShortcutCopy, Action: copyAlias, Visible: true},
			buttonSpec{Label: "Rename", Shortcut: "F2", Action: showCustomAliasInputModal, Visible: true},
			buttonSpec{Label: "Set as symbol name", Shortcut: ShortcutApply, Action: setAliasAsLabel, Visible: true, Primary: true},
		))
		closeModal = closeAliasModal
		modalOpen = true
		helpModal = nil
		detailModal.Close()
		detailModal = nil
		aliasModalCapture = func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			if isCopyShortcut(event) {
				copyAlias()
				return nil
			}
			if event.Key() == tcell.KeyF2 {
				showCustomAliasInputModal()
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				closeAliasModal()
				return nil
			case tcell.KeyEnter:
				if event.Modifiers()&tcell.ModCtrl != 0 {
					return nil
				}
				setAliasAsLabel()
				return nil
			}
			if handler := list.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		setPageRoot(app, overlayRootOn(pageRoot, box, 68, rowSelectionAliasOverlayHeight(len(aliases))))
		app.SetFocus(list)
	}
	showCellRenameModal := func() {
		if !canRenameCurrent() {
			showInfoModal(page.Title, "Rename is available only when a normal data cell is selected.", 64, 10)
			return
		}
		if canAliasCurrent() {
			showAliasModal()
			return
		}
		runIndex := currentRun
		originalRow := currentOriginalRow()
		dataColumn := currentDataColumn()
		item := currentItem()
		if dataColumn < 0 || dataColumn >= len(item.Columns) || originalRow < 0 || originalRow >= len(item.Rows) {
			showInfoModal(page.Title, "No editable cell is selected.", 58, 10)
			return
		}
		currentValue := ""
		if dataColumn < len(item.Rows[originalRow].Cells) {
			currentValue = strings.TrimSpace(item.Rows[originalRow].Cells[dataColumn])
		}
		input := newNameInputField(currentValue)
		message := hintView("")
		pasteStatus := newPasteStatus(func() { app.SetFocus(input) })
		closeInputModal := func() {
			modalOpen = false
			modalText = nil
			helpModal = nil
			detailModal.Close()
			detailModal = nil
			aliasModalCapture = nil
			exportScopeCapture = nil
			if pageRoot != nil {
				setPageRoot(app, pageRoot)
			}
			app.SetFocus(table)
		}
		confirmInput := func() {
			name := strings.TrimSpace(input.GetText())
			if runIndex < 0 || runIndex >= len(page.Items) || originalRow < 0 || originalRow >= len(page.Items[runIndex].Rows) {
				message.SetText("No editable cell is selected.")
				return
			}
			row := page.Items[runIndex].Rows[originalRow]
			if dataColumn >= len(row.Cells) {
				message.SetText("No editable cell is selected.")
				return
			}
			columnID := strings.TrimSpace(item.Columns[dataColumn].ID)
			if page.ApplyCellEdit != nil {
				nextRow, err := page.ApplyCellEdit(runIndex, originalRow, columnID, name)
				if err != nil {
					message.SetText(err.Error())
					return
				}
				if len(nextRow.Cells) > 0 || len(nextRow.DetailPages) > 0 || strings.TrimSpace(nextRow.Detail) != "" {
					row = nextRow
				} else {
					row.Cells[dataColumn] = name
				}
			} else {
				row.Cells[dataColumn] = name
			}
			page.Items[runIndex].Rows[originalRow] = row
			if runIndex >= 0 && runIndex < len(columnWidthsByRun) {
				itemLayout := newRowSelectionLayout(page.Items[runIndex].Columns)
				columnWidthsByRun[runIndex] = rowSelectionColumnWidths(page.Items[runIndex].Columns, page.Items[runIndex].Rows, itemLayout, false)
			}
			if currentRun == runIndex {
				sortRows()
				refresh()
				selectOriginalRow(originalRow, displayColumn(dataColumn))
			}
			closeInputModal()
		}
		paste := func() {
			runInputFieldPaste(app, input, pasteStatus)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Rename cell ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(input, 1, 0, true)
		box.AddItem(message, 1, 0, false)
		box.AddItem(pasteStatus.view, 1, 0, false)
		buttons := modalButtons([]buttonSpec{
			{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeInputModal, Visible: true},
			{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
		}, true, "Rename", ShortcutApply, func(NavAction) {}, confirmInput)
		addButtonRow(box, buttons)
		closeModal = closeInputModal
		modalOpen = true
		modalText = nil
		helpModal = nil
		detailModal.Close()
		detailModal = nil
		aliasModalCapture = singleLineInputCapture(app, buttons, input)
		setPageRoot(app, overlayRootOn(pageRoot, box, renameDialogWidth, renameDialogHeight))
		app.SetFocus(input)
	}
	actions := []buttonSpec{
		{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; result.State = captureState(); app.Stop() }, Visible: page.AllowBack},
		{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { result.Nav = NavHome; result.State = captureState(); app.Stop() }, Visible: page.AllowHome},
		{Label: ButtonCopy, Shortcut: ShortcutCopy, Action: copyCurrent, Visible: true},
		{Label: conciseActionLabel(page.FilterText, ButtonFilter), Shortcut: ShortcutFilter, Action: requestFilter, Visible: true},
		{Label: "Show tree tools", Shortcut: ShortcutTreeTools, Action: toggleTreeTools, Visible: page.TreePanel.Available, Primary: true},
	}
	primaryActions := []buttonSpec{}
	for _, extra := range orderedExtraActions {
		extra := extra
		if strings.TrimSpace(extra.Value) == "" {
			continue
		}
		button := buttonSpec{
			Value:    extra.Value,
			Label:    conciseActionLabel(extra.Label, ButtonRunBLAST),
			Shortcut: firstNonEmptyText(extra.Shortcut, ShortcutBlast),
			Action: func() {
				actionRow := -1
				if extra.TableOnly {
					actionRow = currentOriginalRow()
				}
				runCanvasTreeActionForRow(extra.Value, currentRun, actionRow)
			},
			Visible:     true,
			Primary:     extra.Primary,
			LeftPrimary: extra.LeftPrimary,
			ListOnly:    extra.ListOnly,
			TableOnly:   extra.TableOnly,
		}
		if extra.Primary {
			primaryActions = append(primaryActions, button)
			continue
		}
		actions = append(actions, button)
	}
	actions = append(actions, primaryActions...)
	actions = append(actions,
		buttonSpec{Label: conciseActionLabel(page.GenerateText, ButtonExport), Shortcut: ShortcutExport, Action: func() { requestGenerate(false) }, Visible: true, Primary: true},
		buttonSpec{Label: conciseActionLabel(page.ConfirmText, ButtonView), Shortcut: ShortcutConfirm, Action: viewCurrent, Visible: true, Primary: true},
	)
	body = newButtonFlex()
	if strings.TrimSpace(page.Description) != "" {
		body.AddItem(textBlock(page.Description), 2, 0, false)
	}
	content = tview.NewFlex().SetDirection(tview.FlexColumn)
	body.AddItem(content, 0, 1, true)
	actionButtonRow = buttonRow(actions...)
	addButtonRow(body, actionButtonRow)
	updateAliasButtonVisibility = func() {
		if actionButtonRow == nil {
			return
		}
		listFocused := controlMode == 2
		hasItems := len(page.Items) > 0
		for i := range actionButtonRow.buttons {
			button := &actionButtonRow.buttons[i]
			if strings.EqualFold(strings.TrimSpace(button.Shortcut), ShortcutTreeTools) {
				button.Visible = page.TreePanel.Available
				if treeExpanded() {
					button.Label = "Hide tree tools"
				} else {
					button.Label = "Show tree tools"
				}
				continue
			}
			if strings.EqualFold(strings.TrimSpace(button.Value), "open_tree_viewer") {
				button.Visible = page.TreePanel.PreviewAvailable && treePanelState.Expanded && treePanelState.Focused
				continue
			}
			if strings.EqualFold(strings.TrimSpace(button.Value), "refresh_tree") {
				button.Visible = treePanelState.Focused && treeExpanded()
				continue
			}
			if treePanelState.Focused {
				switch {
				case strings.EqualFold(button.Label, ButtonBack), strings.EqualFold(button.Label, ButtonHome):
					continue
				default:
					button.Visible = false
					continue
				}
			}
			if strings.EqualFold(strings.TrimSpace(button.Shortcut), ShortcutCopy) && strings.EqualFold(button.Label, ButtonCopy) {
				button.Visible = true
				continue
			}
			if strings.EqualFold(strings.TrimSpace(button.Shortcut), ShortcutFilter) {
				button.Visible = true
				continue
			}
			if button.LeftPrimary && controlMode == 1 {
				button.Visible = false
				continue
			}
			if strings.EqualFold(strings.TrimSpace(button.Value), "rename_row") && button.LeftPrimary && button.TableOnly {
				if canAliasCurrent() {
					button.Label = "Aliases"
					button.Action = showAliasModal
					button.Visible = hasItems && controlMode == 0
				} else {
					button.Label = "Rename"
					button.Action = showCellRenameModal
					button.Visible = hasItems && controlMode == 0 && canRenameCurrent()
				}
				continue
			}
			if strings.EqualFold(button.Label, conciseActionLabel(page.GenerateText, ButtonExport)) && strings.EqualFold(button.Shortcut, ShortcutExport) {
				button.Visible = true
				continue
			}
			if strings.EqualFold(button.Label, conciseActionLabel(page.ConfirmText, ButtonView)) && strings.EqualFold(button.Shortcut, ShortcutConfirm) {
				button.Visible = controlMode != 2
				continue
			}
			switch strings.TrimSpace(button.Shortcut) {
			case ShortcutBack, ShortcutHome, ShortcutCopy, ShortcutFilter:
				continue
			}
			for _, extra := range orderedExtraActions {
				if !strings.EqualFold(strings.TrimSpace(button.Shortcut), strings.TrimSpace(firstNonEmptyText(extra.Shortcut, ShortcutBlast))) || !strings.EqualFold(strings.TrimSpace(button.Label), conciseActionLabel(extra.Label, ButtonRunBLAST)) {
					continue
				}
				show := true
				if extra.ListOnly {
					show = listFocused
				}
				if extra.TableOnly {
					show = controlMode == 0
				}
				if extra.RequiresItems && !hasItems {
					show = false
				}
				if controlMode == 1 && button.LeftPrimary {
					show = false
				}
				button.Visible = show
			}
		}
	}
	rebuildActionRow = func() {
		if actionButtonRow == nil {
			return
		}
		if body != nil {
			body.invalidateLayout()
		}
	}
	setControlMode = func(mode int) {
		if mode < 0 || mode > 2 {
			mode = 0
		}
		controlMode = mode
		if controlMode == 2 {
			app.SetFocus(list)
		} else {
			app.SetFocus(table)
		}
		updateAliasButtonVisibility()
		refresh()
		rebuildActionRow()
	}
	updateAliasButtonVisibility()
	rebuildActionRow()
	table.SetSelectionChangedFunc(func(row int, column int) {
		updateAliasButtonVisibility()
		rebuildActionRow()
	})
	shortcutHint := fmt.Sprintf("%s switches focus between Canvas and tree tools when the tree panel is open. %s opens the tree preview.", ShortcutTreeFocus, ShortcutPreview)
	addHints(body, append(page.Hints, shortcutHint, modeHint()))
	pageRoot = pageFrame(pageBreadcrumb(page.Breadcrumb, page.Path), body)
	refresh()
	initializing = false
	setPageRoot(app, pageRoot)
	app.SetFocus(table)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if modalOpen {
			if exportScopeCapture != nil {
				return exportScopeCapture(event)
			}
			if aliasModalCapture != nil {
				return aliasModalCapture(event)
			}
			if helpModal != nil {
				_ = helpModal.HandleKey(app, event, closeModal)
				return nil
			}
			if detailModal != nil {
				if isCopyShortcut(event) {
					item := detailModal.CurrentItem()
					text := detailItemCopyValue(item)
					if text == "" || text == "~" {
						showInfoModal(page.Title, "The selected item is empty.", 58, 10)
						return nil
					}
					if err := writeClipboardText(text); err != nil {
						showInfoModal("Copy failed", err.Error(), 72, 12)
					}
					return nil
				}
				for _, extra := range orderedExtraActions {
					if shortcutMatchesEvent(firstNonEmptyText(extra.Shortcut, ShortcutBlast), event) {
						if detailModal.extra != nil {
							pageIndex, itemIndex := detailModal.CurrentIndexes()
							detailModal.extra(pageIndex, itemIndex)
						}
						return nil
					}
				}
				switch event.Key() {
				case tcell.KeyEscape:
					closeModal()
				case tcell.KeyUp:
					detailModal.list.Move(-1)
				case tcell.KeyDown:
					detailModal.list.Move(1)
				case tcell.KeyLeft:
					detailModal.MovePage(-1)
				case tcell.KeyRight, tcell.KeyTab:
					detailModal.MovePage(1)
				case tcell.KeyBacktab:
					detailModal.MovePage(-1)
				}
				return nil
			}
			switch event.Key() {
			case tcell.KeyEnter, tcell.KeyEscape:
				closeModal()
			case tcell.KeyUp:
				scrollTextView(modalText, -1)
			case tcell.KeyDown:
				scrollTextView(modalText, 1)
			case tcell.KeyPgUp:
				scrollTextView(modalText, -8)
			case tcell.KeyPgDn:
				scrollTextView(modalText, 8)
			}
			return nil
		}
		if treePanelState.Focused && treeExpanded() && treePanel != nil {
			if shortcutMatchesEvent("Ctrl+R", event) {
				runCanvasTreeActionForRow("refresh_tree", currentRun, -1)
				return nil
			}
			if treePreviewShortcutActive(event, treeExpanded()) {
				runCanvasTreeActionForRow("open_tree_viewer", currentRun, -1)
				return nil
			}
			if treeFocusShortcutActive(event, treeExpanded()) {
				setTreeFocus(false)
				updateAliasButtonVisibility()
				rebuildActionRow()
				return nil
			}
			if event.Key() == tcell.KeyTab || event.Key() == tcell.KeyBacktab || event.Key() == tcell.KeyEnter || event.Key() == tcell.KeyLeft || event.Key() == tcell.KeyRight || event.Key() == tcell.KeyUp || event.Key() == tcell.KeyDown || (event.Key() == tcell.KeyRune && event.Rune() == ' ') {
				if treePanel.handleKey(event) {
					return nil
				}
			}
		}
		if shortcutMatchesEvent("Ctrl+L", event) && canAliasCurrent() {
			showAliasModal()
			return nil
		}
		if shortcutMatchesEvent(ShortcutTreeTools, event) && page.TreePanel.Available {
			toggleTreeTools()
			return nil
		}
		if page.TreePanel.PreviewAvailable && !treePanelState.Focused && treePreviewShortcutActive(event, treeExpanded()) {
			runCanvasTreeActionForRow("open_tree_viewer", currentRun, -1)
			return nil
		}
		if treeFocusShortcutActive(event, treeExpanded()) {
			setTreeFocus(!treePanelState.Focused)
			updateAliasButtonVisibility()
			rebuildActionRow()
			return nil
		}
		if isCopyShortcut(event) {
			copyCurrent()
			return nil
		}
		if event.Key() == tcell.KeyF2 && controlMode == 0 {
			if canAliasCurrent() {
				showAliasModal()
				return nil
			}
			if canRenameCurrent() {
				showCellRenameModal()
				return nil
			}
			return nil
		}
		for _, extra := range orderedExtraActions {
			if extra.LeftPrimary && controlMode == 1 {
				continue
			}
			if extra.ListOnly && controlMode != 2 {
				continue
			}
			if extra.TableOnly && controlMode != 0 {
				continue
			}
			if extra.RequiresItems && len(page.Items) == 0 {
				continue
			}
			if event.Key() == tcell.KeyF2 && controlMode == 0 && strings.EqualFold(strings.TrimSpace(extra.Value), "rename_row") {
				continue
			}
			if shortcutMatchesEvent(firstNonEmptyText(extra.Shortcut, ShortcutBlast), event) {
				actionRow := -1
				if extra.TableOnly {
					actionRow = currentOriginalRow()
				}
				runCanvasTreeActionForRow(extra.Value, currentRun, actionRow)
				return nil
			}
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				result.Nav = NavBack
				result.State = captureState()
				app.Stop()
				return nil
			}
		case tcell.KeyCtrlO:
			if page.AllowHome {
				result.Nav = NavHome
				result.State = captureState()
				app.Stop()
				return nil
			}
		case tcell.KeyTab:
			if controlMode != 1 && (controlMode+1)%3 == 1 {
				headerColumn = dataColumnFromSelection()
			}
			if setControlMode != nil {
				setControlMode((controlMode + 1) % 3)
			}
			return nil
		case tcell.KeyCtrlA:
			if len(currentSelected()) > 0 {
				for i := range currentSelected() {
					currentSelected()[i] = currentRowSelectable(i)
					if i < len(currentMSAFlags()) {
						currentMSAFlags()[i] = false
					}
				}
				syncVisibleSelectionMarkers()
				setSelectionHeader()
				refreshList()
			}
			return nil
		case tcell.KeyCtrlF:
			requestFilter()
			return nil
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if setControlMode != nil {
				setControlMode(0)
			} else {
				controlMode = 0
			}
			layout = newRowSelectionLayout(currentItem().Columns)
			table.SetFixed(layout.firstDataRow, rowSelectionFirstDataColumn)
			table.Select(layout.firstDataRow, rowSelectionFirstDataColumn)
			table.SetOffset(0, 0)
			return nil
		case tcell.KeyCtrlD:
			requestGenerate(true)
			return nil
		case tcell.KeyCtrlG:
			requestGenerate(false)
			return nil
		case tcell.KeyEnter:
			viewCurrent()
			return nil
		case tcell.KeyUp:
			if controlMode == 1 {
				if sortableDataColumn(headerColumn) {
					sortState = TableSort{Column: headerColumn, Direction: SortAscending}
					refresh()
				}
				return nil
			}
		case tcell.KeyDown:
			if controlMode == 1 {
				if sortableDataColumn(headerColumn) {
					sortState = TableSort{Column: headerColumn, Direction: SortDescending}
					refresh()
				}
				return nil
			}
		case tcell.KeyLeft:
			if controlMode == 1 {
				for {
					headerColumn--
					if headerColumn < -1 {
						headerColumn = len(currentItem().Columns) - 1
					}
					if sortableDataColumn(headerColumn) {
						break
					}
				}
				refresh()
				return nil
			}
		case tcell.KeyRight:
			if controlMode == 1 {
				for {
					headerColumn++
					if headerColumn >= len(currentItem().Columns) {
						headerColumn = -1
					}
					if sortableDataColumn(headerColumn) {
						break
					}
				}
				refresh()
				return nil
			}
		case tcell.KeyRune:
			if shortcutMatchesEvent(ShortcutClear, event) {
				if len(currentSelected()) > 0 {
					setAll(currentSelected(), false)
					setAll(currentMSAFlags(), false)
					syncVisibleSelectionMarkers()
					setSelectionHeader()
					refreshList()
				}
				return nil
			}
			if event.Rune() == ' ' {
				toggleCurrent()
				return nil
			}
		}
		return event
	})
	if err := runApp(app); err != nil {
		return BlastRunSelectionResult{}, err
	}
	if result.Selected == nil && currentRun >= 0 && currentRun < len(selectedByRun) {
		result.RunIndex = currentRun
		result.Selected = append([]bool(nil), selectedByRun[currentRun]...)
		result.SelectedByRun = cloneBoolMatrix(selectedByRun)
		result.FilterFlagsByRun = cloneBoolMatrix(filterFlagsByRun)
		result.MSAFlagsByRun = cloneBoolMatrix(msaFlagsByRun)
	}
	if !result.State.Valid {
		result.State = captureState()
	}
	return result, nil
}

func RunTaskPage(page TaskPage, task func(update func(string)) error) error {
	_, err := RunTaskValue[struct{}](page, func(update func(string)) (struct{}, error) {
		return struct{}{}, task(update)
	})
	return err
}

func RunTaskPageContext(page TaskPage, task func(ctx context.Context, update func(string)) error) error {
	_, err := RunTaskValueContext[struct{}](page, func(ctx context.Context, update func(string)) (struct{}, error) {
		return struct{}{}, task(ctx, update)
	})
	return err
}

func taskCancelError(page TaskPage) error {
	if page.CancelError != nil {
		return page.CancelError
	}
	return ErrTaskCancelled
}

func waitForTaskStart(ctx context.Context, ready <-chan struct{}) bool {
	timer := time.NewTimer(350 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ready:
		return true
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func RunTaskValueContext[T any](page TaskPage, task func(ctx context.Context, update func(string)) (T, error)) (T, error) {
	return runTaskValue(page, task)
}

func RunProgressTaskValueContext[T any](page TaskPage, task func(ctx context.Context, update func(current int, message string)) (T, error)) (T, error) {
	return runProgressTaskValue(page, task)
}

func RunInfoPage(page InfoPage) (InfoResult, error) {
	app := newApp()
	var result InfoResult
	close := func() {
		app.Stop()
	}
	confirm := func() {
		app.Stop()
	}
	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(page.Title) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	modalBody.AddItem(textPanel(page.Title, page.Message), 0, 1, true)
	addButtonRow(modalBody, closeOnlyModalButtons(nil, true, page.ConfirmText, "Enter", close, confirm))
	addHints(modalBody, page.Hints)

	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, 90, 18))
	app.SetFocus(modalBody)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if event == nil {
			return nil
		}
		switch event.Key() {
		case tcell.KeyEnter:
			confirm()
			return nil
		case tcell.KeyEscape:
			close()
			return nil
		case tcell.KeyCtrlO:
			if page.AllowHome {
				result.Nav = NavHome
				app.Stop()
				return nil
			}
		}
		return event
	})
	if err := runApp(app); err != nil {
		return InfoResult{}, err
	}
	return result, nil
}

func RunActionModalPage(page ActionModalPage) (ActionModalResult, error) {
	app := newApp()
	var result ActionModalResult
	choose := func(value string) {
		result.Value = value
		app.Stop()
	}
	closeValue := actionCloseValue(page.Actions)
	if closeValue == "" && actionLooksLikeClose(page.ConfirmText, page.ConfirmValue) {
		closeValue = page.ConfirmValue
	}
	actions := make([]buttonSpec, 0, len(page.Actions))
	for _, action := range page.Actions {
		action := action
		shortcut := action.Shortcut
		if shortcut == "" && actionLooksLikeClose(action.Label, action.Value) {
			shortcut = "Esc"
		}
		actions = append(actions, buttonSpec{
			Label:    action.Label,
			Shortcut: shortcut,
			Action:   func() { choose(action.Value) },
			Visible:  true,
			Primary:  false,
		})
	}
	confirm := func() {
		if strings.TrimSpace(page.ConfirmValue) != "" {
			choose(page.ConfirmValue)
			return
		}
		if len(page.Actions) > 0 {
			choose(page.Actions[0].Value)
			return
		}
		app.Stop()
	}

	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(page.Title) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	modalBody.AddItem(textPanel(page.Title, page.Message), 0, 1, true)
	buttons := modalButtons(actions, true, page.ConfirmText, "Enter", func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}, confirm)
	addButtonRow(modalBody, buttons)

	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, 90, 18))
	app.SetFocus(buttons)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if buttonRowHandlesShortcut(buttons, event) {
			return nil
		}
		switch event.Key() {
		case tcell.KeyEnter:
			confirm()
			return nil
		case tcell.KeyEscape:
			if closeValue != "" {
				choose(closeValue)
				return nil
			}
			app.Stop()
			return nil
		}
		for _, action := range page.Actions {
			if shortcutMatchesEvent(action.Shortcut, event) {
				choose(action.Value)
				return nil
			}
		}
		return nil
	})
	if err := runApp(app); err != nil {
		return ActionModalResult{}, err
	}
	return result, nil
}

func RunSmallTextInputModal(page SmallTextInputModalPage) (SmallTextInputModalResult, error) {
	app := newApp()
	var result SmallTextInputModalResult
	input := tview.NewInputField().SetLabel(firstNonEmptyText(strings.TrimSpace(page.Label), "name") + " ").SetText(strings.TrimSpace(page.Initial)).SetFieldWidth(24)
	input.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	input.SetLabelColor(tview.Styles.PrimaryTextColor)
	input.SetFieldBackgroundColor(colorPanel)
	message := hintView("")
	confirm := func() {
		text := strings.TrimSpace(input.GetText())
		if text == "" {
			message.SetText("Enter a name.")
			return
		}
		result.Text = text
		app.Stop()
	}
	body := newButtonFlex()
	body.SetBorder(true)
	body.SetTitle(" " + trimColon(page.Title) + " ")
	body.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(body.Box, true)
	attachFocusBorder(body.Box)
	body.AddItem(input, 1, 0, true)
	body.AddItem(message, 1, 0, false)
	buttons := modalButtons([]buttonSpec{
		{Label: ButtonClose, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; app.Stop() }, Visible: true},
	}, true, firstNonEmptyText(strings.TrimSpace(page.ConfirmText), "Rename"), ShortcutApply, func(NavAction) {
		result.Nav = NavBack
		app.Stop()
	}, confirm)
	addButtonRow(body, buttons)
	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), body, 40, 7))
	app.SetFocus(input)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if event == nil {
			return nil
		}
		switch event.Key() {
		case tcell.KeyEscape:
			result.Nav = NavBack
			app.Stop()
			return nil
		case tcell.KeyEnter:
			if event.Modifiers()&tcell.ModCtrl != 0 {
				return nil
			}
			confirm()
			return nil
		case tcell.KeyTab, tcell.KeyBacktab:
			return nil
		}
		if inputFieldEditKey(event) {
			deliverInputFieldKey(input, event, app)
			return nil
		}
		if handle := input.InputHandler(); handle != nil {
			handle(event, func(p tview.Primitive) {
				if p != nil {
					app.SetFocus(p)
				}
			})
			return nil
		}
		return event
	})
	if err := runApp(app); err != nil {
		return SmallTextInputModalResult{}, err
	}
	return result, nil
}

func RunRecoveryModalPage(page RecoveryModalPage) (ActionModalResult, error) {
	return RunActionModalPage(recoveryModalActionPage(page))
}

func recoveryModalActionPage(page RecoveryModalPage) ActionModalPage {
	actions := []Action{
		{Value: "retry", Label: ButtonRetry, Shortcut: ShortcutRetry},
	}
	if page.AllowSkip {
		actions = append(actions, Action{Value: "skip", Label: ButtonSkip, Shortcut: "S"})
	}
	actions = append([]Action{{Value: "close", Label: ButtonClose, Shortcut: "Esc"}}, actions...)
	return ActionModalPage{
		Breadcrumb:   page.Breadcrumb,
		Path:         page.Path,
		Title:        page.Title,
		Message:      page.Message,
		Actions:      actions,
		ConfirmText:  ButtonRetry,
		ConfirmValue: "retry",
	}
}

func detailItemLine(item DetailItem) string {
	label := strings.TrimSpace(item.Label)
	value := displayModalValue(item.Value)
	if label == "" {
		return value
	}
	return label + ": " + value
}

func RunChoiceModalPage(page ChoiceModalPage) (ChoiceResult, error) {
	if len(page.Choices) == 0 {
		return ChoiceResult{}, fmt.Errorf("missing choices")
	}
	choices := choiceModalOptions(page)

	app := newApp()
	var result ChoiceResult
	list := tview.NewList()
	for i, choice := range choices {
		list.AddItem(choice.Label, indentSecondary(choice.Description), rune('1'+i), nil)
	}
	list.SetBorder(true)
	list.SetTitle(" " + trimColon(page.Title) + " ")
	list.SetTitleAlign(tview.AlignCenter)
	list.ShowSecondaryText(true)
	list.SetMainTextColor(tview.Styles.PrimaryTextColor)
	list.SetSecondaryTextColor(tview.Styles.SecondaryTextColor)
	list.SetSelectedTextColor(colorText)
	list.SetSelectedBackgroundColor(tview.Styles.ContrastBackgroundColor)
	setFocusBorder(list.Box, true)
	attachFocusBorder(list.Box)

	confirm := func() {
		index := currentItem(list)
		if index < 0 || index >= len(choices) {
			index = 0
		}
		result.Value = choices[index].Value
		app.Stop()
	}

	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(page.Title) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	if strings.TrimSpace(page.Message) != "" {
		modalBody.AddItem(textBlock(page.Message), 2, 0, false)
	}
	modalBody.AddItem(list, 0, 1, true)
	addButtonRow(modalBody, buttonRow(
		buttonSpec{
			Label:    ButtonClose,
			Shortcut: ShortcutBack,
			Action:   func() { result.Value = "close"; app.Stop() },
			Visible:  page.AllowClose,
		},
		buttonSpec{
			Label:    conciseActionLabel(page.ConfirmText, "OK"),
			Shortcut: "Enter",
			Action:   confirm,
			Visible:  true,
			Primary:  true,
		},
	))

	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, 90, 18))
	app.SetFocus(list)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEnter:
			confirm()
			return nil
		case tcell.KeyEscape:
			if page.AllowClose {
				result.Value = "close"
				app.Stop()
				return nil
			}
			app.Stop()
			return nil
		case tcell.KeyUp:
			list.SetCurrentItem(max(0, list.GetCurrentItem()-1))
			return nil
		case tcell.KeyDown:
			next := list.GetCurrentItem() + 1
			if next >= len(choices) {
				next = len(choices) - 1
			}
			list.SetCurrentItem(next)
			return nil
		case tcell.KeyRune:
			index := int(event.Rune() - '1')
			if index >= 0 && index < len(choices) {
				list.SetCurrentItem(index)
				return nil
			}
		}
		return nil
	})
	if err := runApp(app); err != nil {
		return ChoiceResult{}, err
	}
	return result, nil
}

func choiceModalOptions(page ChoiceModalPage) []Choice {
	choices := append([]Choice(nil), page.Choices...)
	if page.AllowClose {
		choices = append([]Choice{{
			Value:       "close",
			Label:       ButtonClose,
			Description: "Close this dialog",
		}}, choices...)
	}
	return choices
}

func normalizeTUIFastaHeaderMode(mode string, legacyUsePhgo bool) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "phgo":
		return "phgo"
	case "phgo_lite", "phgo-lite", "phgolite":
		return "phgo_lite"
	case "original":
		return "original"
	case "minimal":
		return "minimal"
	case "display_name", "displayname", "display-name":
		return "display_name"
	}
	if legacyUsePhgo {
		return "phgo"
	}
	return "original"
}

func tuiFastaHeaderModeIndex(mode string, values []string) int {
	mode = normalizeTUIFastaHeaderMode(mode, true)
	for i, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), mode) {
			return i
		}
	}
	return 0
}

func RunExportSettingsModal(page ExportSettingsPage) (ExportSettingsResult, error) {
	app := newApp()
	var result ExportSettingsResult
	if page.SnapshotOnly {
		return runSnapshotExportSettingsModal(app, page)
	}
	fileLabel := firstNonEmptyText(page.FileLabel, "File name")
	fileInput := tview.NewInputField().
		SetLabel(fileLabel + " ").
		SetText(page.FileInitial).
		SetFieldWidth(-1)
	fileInput.SetBorder(true)
	fileInput.SetTitle(" " + fileLabel + " ")
	fileInput.SetTitleAlign(tview.AlignCenter)
	fileInput.SetFieldBackgroundColor(colorPanel)
	fileInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	setFocusBorder(fileInput.Box, true)
	attachFocusBorder(fileInput.Box)

	folderLabel := firstNonEmptyText(page.FolderLabel, "Output folder")
	folderInput := tview.NewInputField().
		SetLabel(folderLabel + " ").
		SetText(page.FolderInitial).
		SetFieldWidth(-1)
	folderInput.SetBorder(true)
	folderInput.SetTitle(" " + folderLabel + " ")
	folderInput.SetTitleAlign(tview.AlignCenter)
	folderInput.SetFieldBackgroundColor(colorPanel)
	folderInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	setFocusBorder(folderInput.Box, false)
	attachFocusBorder(folderInput.Box)

	writeReport := page.ReportInitial
	reportBox := newCheckboxModule(firstNonEmptyText(page.ReportLabel, "Data analysis report (PDF)"), func() bool {
		return writeReport
	}, func() {
		writeReport = !writeReport
	})
	reportBox.SetBorder(true)
	reportBox.SetTitle(" Data analysis report ")
	reportBox.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(reportBox.Box, false)
	attachFocusBorder(reportBox.Box)

	writeSession := page.SessionInitial
	sessionBox := newCheckboxModule(firstNonEmptyText(page.SessionLabel, "Save session snapshot (.pgo)"), func() bool {
		return writeSession
	}, func() {
		writeSession = !writeSession
	})
	sessionBox.SetBorder(true)
	sessionBox.SetTitle(" Session snapshot ")
	sessionBox.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(sessionBox.Box, false)
	attachFocusBorder(sessionBox.Box)

	writeText := page.WriteText
	writeAllRows := false
	writeExcel := page.WriteExcel
	writeRawExcel := page.WriteRawExcel
	fastaHeaderMode := normalizeTUIFastaHeaderMode(page.FastaHeaderMode, page.UsePhgoHeader)
	prependOnlyFirstQuery := page.PrependOnlyFirstQuery
	outputTextBox := newCheckboxModule("Write FASTA file", func() bool { return writeText }, func() { writeText = !writeText })
	outputExcelBox := newCheckboxModule("Write Excel file", func() bool { return writeExcel }, func() { writeExcel = !writeExcel })
	outputRawBox := newCheckboxModule("Write raw Excel and raw FASTA files", func() bool { return writeRawExcel }, func() { writeRawExcel = !writeRawExcel })
	prependFirstBox := newCheckboxModule("FASTA query records: prepend first query only", func() bool { return prependOnlyFirstQuery }, func() { prependOnlyFirstQuery = !prependOnlyFirstQuery })
	outputAllRowsBox := newCheckboxModule("Write all rows, including unchecked rows", func() bool { return writeAllRows }, func() { writeAllRows = !writeAllRows })
	fastaHeaderValues := []string{"phgo", "phgo_lite", "original", "minimal"}
	fastaHeaderOptions := []string{"Use PHgo FASTA headers", "Use PHgo Lite FASTA headers", "Use original FASTA headers", "Use minimal ID-only headers"}
	if page.ShowAllRowsFasta {
		fastaHeaderValues = append(fastaHeaderValues, "display_name")
		fastaHeaderOptions = append(fastaHeaderOptions, "Use display-name-only headers")
	}
	fastaHeaderDropDown := tview.NewDropDown().
		SetLabel("head type ").
		SetFieldWidth(32).
		SetOptions(fastaHeaderOptions, func(_ string, index int) {
			if index >= 0 && index < len(fastaHeaderValues) {
				fastaHeaderMode = fastaHeaderValues[index]
			}
		})
	fastaHeaderDropDown.SetCurrentOption(tuiFastaHeaderModeIndex(fastaHeaderMode, fastaHeaderValues))
	fastaHeaderDropDown.SetFieldBackgroundColor(colorPanel)
	fastaHeaderDropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	fastaHeaderDropDown.SetLabelColor(tview.Styles.PrimaryTextColor)
	for _, box := range []*checkboxModule{outputTextBox, outputAllRowsBox, outputExcelBox, outputRawBox, prependFirstBox} {
		box.SetBorder(false)
	}

	showFileModule := !page.AllowFolder || !page.AllowEmptyFile
	showWriteText := page.ShowWriteText || (!page.ShowWriteExcel && !page.ShowWriteRawExcel && !page.ShowFastaHeaderMode)
	showAllRowsFasta := page.ShowAllRowsFasta
	showWriteExcel := page.ShowWriteExcel
	showWriteRawExcel := page.ShowWriteRawExcel
	showFastaHeaderMode := page.ShowFastaHeaderMode
	showReport := page.ShowReport
	showSession := page.ShowSession || page.SessionInitial || strings.TrimSpace(page.SessionLabel) != ""
	fileModule := clipPrimitive(fileInput)
	folderModule := clipPrimitive(folderInput)
	type exportModule struct {
		primitive tview.Primitive
		input     *tview.InputField
		group     int
	}
	fields := make([]exportModule, 0, 3)
	if showFileModule {
		fields = append(fields, exportModule{primitive: fileModule, input: fileInput, group: 0})
	}
	if page.AllowFolder {
		fields = append(fields, exportModule{primitive: folderModule, input: folderInput, group: 1})
	}
	if showWriteText {
		fields = append(fields, exportModule{primitive: outputTextBox, group: 2})
	}
	if showAllRowsFasta {
		fields = append(fields, exportModule{primitive: outputAllRowsBox, group: 2})
	}
	if showWriteExcel {
		fields = append(fields, exportModule{primitive: outputExcelBox, group: 2})
	}
	if showWriteRawExcel {
		fields = append(fields, exportModule{primitive: outputRawBox, group: 2})
	}
	if showFastaHeaderMode {
		fields = append(fields, exportModule{primitive: fastaHeaderDropDown, group: 2})
	}
	if page.ShowFamilyQueryPrepend {
		fields = append(fields, exportModule{primitive: prependFirstBox, group: 2})
	}
	if showReport {
		fields = append(fields, exportModule{primitive: reportBox, group: 3})
	}
	if showSession {
		fields = append(fields, exportModule{primitive: sessionBox, group: 3})
	}
	focusIndex := 0
	var outputGroup *buttonFlex
	focusCurrent := func() {
		currentGroup := fields[focusIndex].group
		for i, field := range fields {
			if box := primitiveBox(field.primitive); box != nil {
				setFocusBorder(box, i == focusIndex)
			}
		}
		if outputGroup != nil {
			setFocusBorder(outputGroup.Box, currentGroup == 2)
		}
		app.SetFocus(fields[focusIndex].primitive)
	}
	submitExportSettings := func() {
		result.FileName = strings.TrimSpace(fileInput.GetText())
		result.FolderName = strings.TrimSpace(folderInput.GetText())
		result.WriteReport = writeReport
		result.WriteSession = writeSession
		result.WriteText = writeText
		result.WriteAllRows = writeAllRows
		result.WriteExcel = writeExcel
		result.WriteRawExcel = writeRawExcel
		result.FastaHeaderMode = normalizeTUIFastaHeaderMode(fastaHeaderMode, true)
		result.UsePhgoHeader = result.FastaHeaderMode == "phgo"
		result.PrependOnlyFirstQuery = prependOnlyFirstQuery
		app.Stop()
	}
	focusFirstInGroup := func(group int) bool {
		for i, field := range fields {
			if field.group == group {
				focusIndex = i
				focusCurrent()
				return true
			}
		}
		return false
	}
	focusNextModule := func(wrap bool, submitAtEnd bool) {
		currentGroup := fields[focusIndex].group
		for next := focusIndex + 1; next < len(fields); next++ {
			if fields[next].group != currentGroup {
				focusIndex = next
				focusCurrent()
				return
			}
		}
		if submitAtEnd {
			submitExportSettings()
			return
		}
		if wrap {
			_ = focusFirstInGroup(fields[0].group)
		}
	}
	focusPreviousModule := func() {
		currentGroup := fields[focusIndex].group
		previousGroup := -1
		for i := focusIndex - 1; i >= 0; i-- {
			if fields[i].group != currentGroup {
				previousGroup = fields[i].group
				break
			}
		}
		if previousGroup < 0 {
			previousGroup = fields[len(fields)-1].group
		}
		_ = focusFirstInGroup(previousGroup)
	}
	focusWithinModule := func(delta int) {
		currentGroup := fields[focusIndex].group
		next := focusIndex + delta
		for next >= 0 && next < len(fields) && fields[next].group == currentGroup {
			focusIndex = next
			focusCurrent()
			return
		}
	}
	closeWithNav := func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}
	pasteStatus := newPasteStatus(focusCurrent)
	paste := func() {
		target := fields[focusIndex].input
		if target == nil {
			pasteStatus.view.SetTextColor(colorMuted)
			pasteStatus.view.SetText("Paste is available only in text fields.")
			focusCurrent()
			return
		}
		runInlinePaste(app, pasteStatus, func(text string) {
			if handler := target.PasteHandler(); handler != nil {
				handler(text, func(p tview.Primitive) { app.SetFocus(p) })
			}
		})
	}

	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(page.Title) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	messageHeight := 0
	if strings.TrimSpace(page.Message) != "" {
		messageHeight = minInt(4, maxInt(2, textViewLineCount(page.Message)))
		modalBody.AddItem(textBlock(page.Message), messageHeight, 0, false)
	}
	contentHeight := messageHeight
	if showFileModule {
		modalBody.AddItem(fileModule, 3, 0, true)
		contentHeight += 3
	}
	if page.AllowFolder {
		modalBody.AddItem(folderModule, 3, 0, !showFileModule)
		contentHeight += 3
	}
	outputGroup = newButtonFlex()
	outputGroup.SetBorder(true)
	outputGroup.SetTitle(" Files to generate ")
	outputGroup.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(outputGroup.Box, false)
	attachFocusBorder(outputGroup.Box)
	outputHelp := "Choose which files to generate."
	if showWriteText && showWriteExcel && showWriteRawExcel {
		outputHelp = "FASTA exports selected peptide sequences. Excel exports selected rows.\nRaw exports every table row to _raw.xlsx, and also writes _raw.fasta when FASTA export is enabled."
	} else if showWriteText && !showWriteExcel && !showWriteRawExcel {
		outputHelp = "FASTA exports all selected canvas sequences in the current canvas order."
	}
	outputHelpHeight := minInt(3, maxInt(2, textViewLineCount(outputHelp)))
	outputGroup.AddItem(textBlock(outputHelp), outputHelpHeight, 0, false)
	outputGroupHeight := outputHelpHeight
	if showWriteText {
		outputGroup.AddItem(outputTextBox, 1, 0, false)
		outputGroupHeight++
	}
	if showAllRowsFasta {
		outputGroup.AddItem(outputAllRowsBox, 1, 0, false)
		outputGroupHeight++
	}
	if showWriteExcel {
		outputGroup.AddItem(outputExcelBox, 1, 0, false)
		outputGroupHeight++
	}
	if showWriteRawExcel {
		outputGroup.AddItem(outputRawBox, 1, 0, false)
		outputGroupHeight++
	}
	if showFastaHeaderMode {
		outputGroup.AddItem(fastaHeaderDropDown, 1, 0, false)
		outputGroupHeight++
	}
	if page.ShowFamilyQueryPrepend {
		outputGroup.AddItem(prependFirstBox, 1, 0, false)
		outputGroupHeight++
	}
	outputGroupHeight += 2
	modalBody.AddItem(outputGroup, outputGroupHeight, 0, false)
	contentHeight += outputGroupHeight
	if showReport {
		modalBody.AddItem(reportBox, 3, 0, false)
		contentHeight += 3
	}
	if showSession {
		modalBody.AddItem(sessionBox, 3, 0, false)
		contentHeight += 3
	}
	modalBody.AddItem(pasteStatus.view, 1, 0, false)
	contentHeight += 1
	addButtonRow(modalBody, closeOnlyModalButtons([]buttonSpec{
		{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
	}, true, page.ConfirmText, "Enter", func() { closeWithNav(NavBack) }, submitExportSettings))
	contentHeight += 1
	addHints(modalBody, []string{"Tab switches modules. Up/Down moves inside the current module. Enter moves to the next module; from the final module it starts export. Space toggles options or opens the FASTA header menu."})
	contentHeight += 1

	height := contentHeight + 2
	width := 118
	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, width, height))
	focusCurrent()
	fileInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			focusNextModule(false, true)
		}
	})
	folderInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			focusNextModule(false, true)
		}
	})
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if event == nil || len(fields) == 0 {
			return nil
		}
		current := fields[focusIndex]
		currentDropDown, currentIsDropDown := current.primitive.(*tview.DropDown)
		switch event.Key() {
		case tcell.KeyEscape:
			if currentIsDropDown && currentDropDown.IsOpen() {
				deliverDropDownKey(currentDropDown, event, app)
				return nil
			}
			if page.AllowBack {
				closeWithNav(NavBack)
				return nil
			}
		case tcell.KeyCtrlV:
			paste()
			return nil
		case tcell.KeyTab:
			if currentIsDropDown && currentDropDown.IsOpen() {
				deliverDropDownKey(currentDropDown, event, app)
				return nil
			}
			focusNextModule(true, false)
			return nil
		case tcell.KeyBacktab:
			if currentIsDropDown && currentDropDown.IsOpen() {
				deliverDropDownKey(currentDropDown, event, app)
				return nil
			}
			focusPreviousModule()
			return nil
		case tcell.KeyEnter:
			if currentIsDropDown && currentDropDown.IsOpen() {
				deliverDropDownKey(currentDropDown, event, app)
				return nil
			}
			focusNextModule(false, true)
			return nil
		case tcell.KeyUp:
			if currentIsDropDown && currentDropDown.IsOpen() {
				deliverDropDownKey(currentDropDown, event, app)
				return nil
			}
			focusWithinModule(-1)
			return nil
		case tcell.KeyDown:
			if currentIsDropDown && currentDropDown.IsOpen() {
				deliverDropDownKey(currentDropDown, event, app)
				return nil
			}
			focusWithinModule(1)
			return nil
		case tcell.KeyRune:
			if currentIsDropDown {
				if event.Rune() == ' ' {
					deliverDropDownKey(currentDropDown, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), app)
				} else if currentDropDown.IsOpen() {
					deliverDropDownKey(currentDropDown, event, app)
				}
				return nil
			}
			if event.Rune() == ' ' && current.input == nil {
				if box, ok := current.primitive.(*checkboxModule); ok {
					box.toggleChecked()
				}
				return nil
			}
			if current.input != nil {
				deliverInputFieldKey(current.input, event, app)
				return nil
			}
		}
		if currentIsDropDown && currentDropDown.IsOpen() {
			deliverDropDownKey(currentDropDown, event, app)
			return nil
		}
		if current.input != nil && inputFieldEditKey(event) {
			deliverInputFieldKey(current.input, event, app)
			return nil
		}
		return nil
	})
	if err := runApp(app); err != nil {
		return ExportSettingsResult{}, err
	}
	return result, nil
}

func runSnapshotExportSettingsModal(app *tview.Application, page ExportSettingsPage) (ExportSettingsResult, error) {
	var result ExportSettingsResult
	fileLabel := firstNonEmptyText(page.FileLabel, "File name")
	fileInput := tview.NewInputField().
		SetLabel(fileLabel + " ").
		SetText(page.FileInitial).
		SetFieldWidth(-1)
	fileInput.SetBorder(true)
	fileInput.SetTitle(" " + fileLabel + " ")
	fileInput.SetTitleAlign(tview.AlignCenter)
	fileInput.SetFieldBackgroundColor(colorPanel)
	fileInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	setFocusBorder(fileInput.Box, true)
	attachFocusBorder(fileInput.Box)

	writeSession := page.SessionInitial
	sessionBox := newCheckboxModule(firstNonEmptyText(page.SessionLabel, "Session snapshot (.pgo)"), func() bool {
		return writeSession
	}, func() {
		writeSession = !writeSession
	})
	sessionBox.SetBorder(true)
	sessionBox.SetTitle(" Snapshot file ")
	sessionBox.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(sessionBox.Box, false)
	attachFocusBorder(sessionBox.Box)

	fields := []tview.Primitive{clipPrimitive(fileInput), sessionBox}
	focusIndex := 0
	focusCurrent := func() {
		for i, field := range fields {
			if box := primitiveBox(field); box != nil {
				setFocusBorder(box, i == focusIndex)
			}
		}
		app.SetFocus(fields[focusIndex])
	}
	closeWithNav := func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}
	submit := func() {
		result.FileName = strings.TrimSpace(fileInput.GetText())
		result.WriteSession = writeSession
		app.Stop()
	}
	focusNext := func() {
		focusIndex++
		if focusIndex >= len(fields) {
			submit()
			return
		}
		focusCurrent()
	}
	focusPrevious := func() {
		focusIndex--
		if focusIndex < 0 {
			focusIndex = len(fields) - 1
		}
		focusCurrent()
	}
	pasteStatus := newPasteStatus(focusCurrent)
	paste := func() {
		if focusIndex != 0 {
			pasteStatus.view.SetTextColor(colorMuted)
			pasteStatus.view.SetText("Paste is available only in the file name field.")
			focusCurrent()
			return
		}
		runInlinePaste(app, pasteStatus, func(text string) {
			if handler := fileInput.PasteHandler(); handler != nil {
				handler(text, func(p tview.Primitive) { app.SetFocus(p) })
			}
		})
	}

	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(page.Title) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	contentHeight := 0
	if strings.TrimSpace(page.Message) != "" {
		messageHeight := minInt(4, maxInt(2, textViewLineCount(page.Message)))
		modalBody.AddItem(textBlock(page.Message), messageHeight, 0, false)
		contentHeight += messageHeight
	}
	modalBody.AddItem(fields[0], 3, 0, true)
	modalBody.AddItem(fields[1], 3, 0, false)
	modalBody.AddItem(pasteStatus.view, 1, 0, false)
	contentHeight += 7
	addButtonRow(modalBody, closeOnlyModalButtons([]buttonSpec{
		{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
	}, true, page.ConfirmText, "Enter", func() { closeWithNav(NavBack) }, submit))
	contentHeight++
	addHints(modalBody, []string{"Tab switches fields. Space toggles the snapshot option. Enter saves from the final field."})
	contentHeight++

	height := modalHeightForContent(contentHeight+2, 13, 18)
	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, 90, height))
	focusCurrent()
	fileInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			focusNext()
		}
	})
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if event == nil {
			return nil
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				closeWithNav(NavBack)
			}
			return nil
		case tcell.KeyCtrlO:
			if page.AllowHome {
				closeWithNav(NavHome)
			}
			return nil
		case tcell.KeyCtrlV:
			paste()
			return nil
		case tcell.KeyTab:
			focusNext()
			return nil
		case tcell.KeyBacktab:
			focusPrevious()
			return nil
		case tcell.KeyEnter:
			focusNext()
			return nil
		case tcell.KeyRune:
			if focusIndex == 1 && event.Rune() == ' ' {
				sessionBox.toggleChecked()
				return nil
			}
			if focusIndex == 0 {
				deliverInputFieldKey(fileInput, event, app)
				return nil
			}
		}
		if focusIndex == 0 && inputFieldEditKey(event) {
			deliverInputFieldKey(fileInput, event, app)
			return nil
		}
		return nil
	})
	if err := runApp(app); err != nil {
		return ExportSettingsResult{}, err
	}
	return result, nil
}

func RunBlastParametersModal(page BlastParametersPage) (BlastParametersResult, error) {
	app := newApp()
	result := BlastParametersResult{Request: page.Initial}
	request := page.Initial
	programs := make([]string, 0, len(page.Programs))
	seenPrograms := make(map[string]struct{}, len(page.Programs))
	for _, program := range page.Programs {
		program = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(program), "local:"))
		if program == "" {
			continue
		}
		if _, exists := seenPrograms[program]; exists {
			continue
		}
		seenPrograms[program] = struct{}{}
		programs = append(programs, program)
	}
	if len(programs) == 0 {
		programs = []string{"BLASTN", "BLASTX", "TBLASTN", "BLASTP"}
	}
	selectedProgram := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(request.Program), "local:"))
	programIndex := 0
	for index, program := range programs {
		if program == selectedProgram {
			programIndex = index
			break
		}
	}
	selectedProgram = programs[programIndex]

	matrices := []string{"BLOSUM62", "BLOSUM45", "BLOSUM50", "BLOSUM80", "BLOSUM90", "PAM30", "PAM70", "PAM250"}
	selectedMatrix := strings.ToUpper(strings.TrimSpace(request.ComparisonMatrix))
	if selectedMatrix == "" || strings.EqualFold(selectedMatrix, "default") {
		selectedMatrix = "BLOSUM62"
	}
	matrixIndex := 0
	for index, matrix := range matrices {
		if matrix == selectedMatrix {
			matrixIndex = index
			break
		}
	}
	selectedMatrix = matrices[matrixIndex]

	programDropDown := tview.NewDropDown().SetLabel("Program ")
	programDropDown.SetOptions(programs, nil)
	programDropDown.SetCurrentOption(programIndex)
	programDropDown.SetSelectedFunc(func(text string, _ int) { selectedProgram = text })
	programDropDown.SetFieldBackgroundColor(colorPanel)
	programDropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	programDropDown.SetLabelColor(tview.Styles.PrimaryTextColor)

	eValueInput := tview.NewInputField().SetLabel("E-value threshold ").SetText(firstNonEmptyText(strings.TrimSpace(request.EValue), "0.1")).SetFieldWidth(18)
	wordSizeInput := tview.NewInputField().SetLabel("Word size ").SetText(firstNonEmptyText(strings.TrimSpace(request.WordLength), "default")).SetFieldWidth(12)
	matrixDropDown := tview.NewDropDown().SetLabel("Protein matrix ")
	matrixDropDown.SetOptions(matrices, nil)
	matrixDropDown.SetCurrentOption(matrixIndex)
	matrixDropDown.SetSelectedFunc(func(text string, _ int) { selectedMatrix = text })
	matrixDropDown.SetFieldBackgroundColor(colorPanel)
	matrixDropDown.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	matrixDropDown.SetLabelColor(tview.Styles.PrimaryTextColor)
	maximumInput := tview.NewInputField().SetLabel("Maximum target sequences ").SetText(strconv.Itoa(maxInt(1, request.AlignmentsToShow))).SetFieldWidth(10)
	for _, input := range []*tview.InputField{eValueInput, wordSizeInput, maximumInput} {
		input.SetFieldTextColor(tview.Styles.PrimaryTextColor)
		input.SetLabelColor(tview.Styles.PrimaryTextColor)
	}
	allowGaps := request.AllowGaps
	filterQuery := request.FilterQuery
	gapsBox := newCheckboxModule("Allow gapped alignments", func() bool { return allowGaps }, func() { allowGaps = !allowGaps })
	filterBox := newCheckboxModule("Filter low-complexity query regions", func() bool { return filterQuery }, func() { filterQuery = !filterQuery })
	gapsBox.SetBorder(false)
	filterBox.SetBorder(false)

	searchModule := newButtonFlex()
	searchModule.SetBorder(true)
	searchModule.SetTitle(" Search mode ")
	searchModule.SetTitleAlign(tview.AlignCenter)
	searchModule.AddItem(programDropDown, 1, 0, true)
	searchModule.AddItem(textBlock("Choose the query/target translation mode. The target type follows the program automatically."), 2, 0, false)
	attachFocusBorder(searchModule.Box)

	sensitivityModule := newButtonFlex()
	sensitivityModule.SetBorder(true)
	sensitivityModule.SetTitle(" Sensitivity ")
	sensitivityModule.SetTitleAlign(tview.AlignCenter)
	sensitivityModule.AddItem(eValueInput, 1, 0, true)
	sensitivityModule.AddItem(wordSizeInput, 1, 0, false)
	sensitivityModule.AddItem(matrixDropDown, 1, 0, false)
	sensitivityModule.AddItem(textBlock("Defaults match Phytozome: E-value 0.1; BLASTN word size 7; protein programs use their native default word size and BLOSUM62."), 3, 0, false)
	attachFocusBorder(sensitivityModule.Box)

	resultsModule := newButtonFlex()
	resultsModule.SetBorder(true)
	resultsModule.SetTitle(" Results and filtering ")
	resultsModule.SetTitleAlign(tview.AlignCenter)
	resultsModule.AddItem(maximumInput, 1, 0, true)
	resultsModule.AddItem(gapsBox, 1, 0, false)
	resultsModule.AddItem(filterBox, 1, 0, false)
	resultsModule.AddItem(textBlock("The maximum limits reported targets. Filtering uses DUST for BLASTN and SEG for protein-query comparisons."), 2, 0, false)
	attachFocusBorder(resultsModule.Box)

	validation := tview.NewTextView().SetDynamicColors(true).SetTextColor(colorSelectionOff)
	validation.SetTextAlign(tview.AlignLeft)
	groups := [][]tview.Primitive{{programDropDown}, {eValueInput, wordSizeInput, matrixDropDown}, {maximumInput, gapsBox, filterBox}}
	modules := []*buttonFlex{searchModule, sensitivityModule, resultsModule}
	groupIndex := 0
	controlIndexes := []int{0, 0, 0}
	setFocus := func() {}
	setFocus = func() {
		for index, module := range modules {
			setFocusBorder(module.Box, index == groupIndex)
		}
		controls := groups[groupIndex]
		controlIndex := controlIndexes[groupIndex]
		if controlIndex < 0 || controlIndex >= len(controls) {
			controlIndex = 0
			controlIndexes[groupIndex] = 0
		}
		app.SetFocus(controls[controlIndex])
	}
	syncFocus := func() {
		current := app.GetFocus()
		for gi, controls := range groups {
			for ci, control := range controls {
				if current == control {
					groupIndex = gi
					controlIndexes[gi] = ci
					return
				}
			}
		}
	}
	moveGroup := func(delta int) {
		groupIndex += delta
		if groupIndex < 0 {
			groupIndex = len(groups) - 1
		}
		if groupIndex >= len(groups) {
			groupIndex = 0
		}
		setFocus()
	}
	moveControl := func(delta int) {
		controls := groups[groupIndex]
		controlIndexes[groupIndex] += delta
		if controlIndexes[groupIndex] < 0 {
			controlIndexes[groupIndex] = len(controls) - 1
		}
		if controlIndexes[groupIndex] >= len(controls) {
			controlIndexes[groupIndex] = 0
		}
		setFocus()
	}
	currentDropDown := func() *tview.DropDown {
		control := groups[groupIndex][controlIndexes[groupIndex]]
		dropDown, _ := control.(*tview.DropDown)
		return dropDown
	}
	showHelp := func() { _ = openOnlineHelp(helpTopicBlastParameters) }
	closeWithNav := func(nav NavAction) { result.Nav = nav; app.Stop() }
	confirm := func() {
		eValue := strings.TrimSpace(eValueInput.GetText())
		parsedEValue, err := strconv.ParseFloat(eValue, 64)
		if err != nil || parsedEValue <= 0 || math.IsInf(parsedEValue, 0) || math.IsNaN(parsedEValue) {
			validation.SetText("E-value must be a finite number greater than zero.")
			groupIndex, controlIndexes[1] = 1, 0
			setFocus()
			return
		}
		wordSize := strings.TrimSpace(wordSizeInput.GetText())
		if wordSize == "" {
			wordSize = "default"
		}
		if !strings.EqualFold(wordSize, "default") && wordSize != "0" {
			parsed, parseErr := strconv.Atoi(wordSize)
			if parseErr != nil || parsed <= 0 {
				validation.SetText("Word size must be 'default' or a positive whole number.")
				groupIndex, controlIndexes[1] = 1, 1
				setFocus()
				return
			}
		}
		maximum, err := strconv.Atoi(strings.TrimSpace(maximumInput.GetText()))
		if err != nil || maximum <= 0 {
			validation.SetText("Maximum target sequences must be a positive whole number.")
			groupIndex, controlIndexes[2] = 2, 0
			setFocus()
			return
		}
		request.Program = selectedProgram
		request.EValue = eValue
		request.WordLength = wordSize
		request.ComparisonMatrix = selectedMatrix
		request.AlignmentsToShow = maximum
		request.AllowGaps = allowGaps
		request.FilterQuery = filterQuery
		result.Request = request
		app.Stop()
	}

	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(firstNonEmptyText(page.Title, "BLAST parameters")) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	if strings.TrimSpace(page.Message) != "" {
		modalBody.AddItem(textBlock(page.Message), 3, 0, false)
	}
	modalBody.AddItem(searchModule, 5, 0, true)
	modalBody.AddItem(sensitivityModule, 8, 0, true)
	modalBody.AddItem(resultsModule, 7, 0, true)
	modalBody.AddItem(validation, 1, 0, false)
	addButtonRow(modalBody, closeOnlyModalButtons([]buttonSpec{{Label: ButtonHelp, Shortcut: ShortcutHelp, Action: showHelp, Visible: true}}, true, firstNonEmptyText(page.ConfirmText, ButtonRunBLAST), "Enter", func() { closeWithNav(NavBack) }, confirm))
	addHints(modalBody, []string{"Tab sections | Up/Down controls | Left/Right edit | Space open/toggle/select | Enter next/run | Esc closes a menu | F1 help"})
	height := modalHeightForContent(2+3+5+8+7+1+1+2, 29, 36)
	setPageRoot(app, infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, 112, height))
	setFocus()
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if event == nil {
			return nil
		}
		syncFocus()
		dropDown := currentDropDown()
		if shortcutMatchesEvent(ShortcutHelp, event) {
			showHelp()
			return nil
		}
		if dropDown != nil && dropDown.IsOpen() {
			switch event.Key() {
			case tcell.KeyEscape, tcell.KeyUp, tcell.KeyDown:
				deliverDropDownKey(dropDown, event, app)
				return nil
			case tcell.KeyRune:
				if event.Rune() == ' ' {
					deliverDropDownKey(dropDown, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), app)
					return nil
				}
			}
			deliverDropDownKey(dropDown, event, app)
			return nil
		}
		if input, ok := groups[groupIndex][controlIndexes[groupIndex]].(*tview.InputField); ok && event.Key() != tcell.KeyUp && event.Key() != tcell.KeyDown && event.Key() != tcell.KeyTab && event.Key() != tcell.KeyBacktab && event.Key() != tcell.KeyEnter && inputFieldEditKey(event) {
			deliverInputFieldKey(input, event, app)
			return nil
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				closeWithNav(NavBack)
			}
			return nil
		case tcell.KeyTab:
			moveGroup(1)
			return nil
		case tcell.KeyBacktab:
			moveGroup(-1)
			return nil
		case tcell.KeyUp:
			moveControl(-1)
			return nil
		case tcell.KeyDown:
			moveControl(1)
			return nil
		case tcell.KeyEnter:
			if groupIndex < len(groups)-1 {
				moveGroup(1)
			} else {
				confirm()
			}
			return nil
		case tcell.KeyRune:
			if event.Rune() == ' ' {
				if dropDown != nil {
					deliverDropDownKey(dropDown, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), app)
					return nil
				}
				if box, ok := groups[groupIndex][controlIndexes[groupIndex]].(*checkboxModule); ok {
					box.toggleChecked()
					return nil
				}
			}
		}
		return nil
	})
	if err := runApp(app); err != nil {
		return BlastParametersResult{}, err
	}
	return result, nil
}

func RunExternalReferenceModal(page ExternalReferencePage) (ExternalReferenceResult, error) {
	app := newApp()
	var result ExternalReferenceResult
	autoLabelHits := page.AutoLabelInitial
	useUniProt := page.UniProtInitial
	useInterPro := page.InterProInitial
	useMotifChecker := page.MotifCheckerInitial
	motifPatterns := page.MotifPatternsInitial
	settings := normalizeTUIInterProSettings(page.InterProSettings)
	var mainRoot tview.Primitive
	autoLabelBox := newCheckboxModule(firstNonEmptyText(page.AutoLabelLabel, "Auto identify BLAST hit symbol names"), func() bool {
		return autoLabelHits
	}, func() {
		autoLabelHits = !autoLabelHits
	})
	autoLabelBox.SetBorder(true)
	autoLabelBox.SetTitle(" BLAST hit symbol names ")
	autoLabelBox.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(autoLabelBox.Box, false)
	attachFocusBorder(autoLabelBox.Box)
	uniProtBox := newCheckboxModule(firstNonEmptyText(page.UniProtLabel, "Add UniProt annotation columns"), func() bool {
		return useUniProt
	}, func() {
		useUniProt = !useUniProt
	})
	uniProtBox.SetBorder(true)
	uniProtBox.SetTitle(" UniProt ")
	uniProtBox.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(uniProtBox.Box, false)
	attachFocusBorder(uniProtBox.Box)
	interProBox := newCheckboxModule(firstNonEmptyText(page.InterProLabel, "Add InterPro domain-evidence columns"), func() bool {
		return useInterPro
	}, func() {
		useInterPro = !useInterPro
	})
	interProBox.SetBorder(false)
	setFocusBorder(interProBox.Box, false)
	attachFocusBorder(interProBox.Box)
	motifBox := newCheckboxModule("Check configured motifs in hit sequences", func() bool { return useMotifChecker }, func() { useMotifChecker = !useMotifChecker })
	// The outer module owns the single section border/title. Keep the checkbox
	// itself borderless so it aligns with the Auto-label and UniProt peer rows.
	motifBox.SetBorder(false)
	attachFocusBorder(motifBox.Box)
	motifInput := tview.NewInputField().SetLabel("Motifs (comma-separated)").SetText(motifPatterns).SetFieldWidth(60)
	motifInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	motifInput.SetLabelColor(tview.Styles.PrimaryTextColor)
	motifPasteStatus := newPasteStatus(func() { app.SetFocus(motifInput) })
	pasteMotifs := func() {
		runInputFieldPaste(app, motifInput, motifPasteStatus)
	}

	compareInterProBox := newCheckboxModule("Compare the seven InterPro columns with the original query", func() bool {
		return settings.CompareWithQuery
	}, func() {
		settings.CompareWithQuery = !settings.CompareWithQuery
	})
	compareInterProBox.SetBorder(false)

	params := newButtonFlex()
	params.SetBorder(true)
	params.SetTitle(" InterPro query comparison ")
	params.SetTitleAlign(tview.AlignCenter)
	params.AddItem(compareInterProBox, 1, 0, true)
	params.AddItem(textBlock("When enabled, PHgo colors hit InterPro values against the original query: green for exact matches, yellow for supersets or compatible shared regions, and red for identical region projects with different lengths. Coverage is green at 100%. Disable this switch to keep every InterPro cell uncolored."), 4, 0, false)
	setFocusBorder(params.Box, false)
	attachFocusBorder(params.Box)

	interProModule := newButtonFlex()
	interProModule.SetBorder(true)
	interProModule.SetTitle(" InterPro ")
	interProModule.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(interProModule.Box, false)
	attachFocusBorder(interProModule.Box)
	interProModule.AddItem(interProBox, 1, 0, true)
	interProModule.AddItem(params, 0, 1, false)

	motifModule := newButtonFlex()
	motifModule.SetBorder(true)
	motifModule.SetTitle(" Motif checker ")
	motifModule.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(motifModule.Box, false)
	attachFocusBorder(motifModule.Box)
	motifModule.AddItem(motifBox, 1, 0, true)
	motifModule.AddItem(textBlock("Search complete motif patterns in each BLAST hit protein sequence. X matches one non-gap residue; - matches a gap; ... matches zero or more residues/gaps; [A/B] and (A/B) allow alternatives. Separate motifs with , or ，."), 2, 0, false)
	motifInputRow := tview.NewFlex().SetDirection(tview.FlexColumn)
	motifInputRow.AddItem(motifInput, 0, 1, false)
	motifInputRow.AddItem(motifPasteStatus.view, 36, 0, false)
	motifModule.AddItem(motifInputRow, 1, 0, false)

	closeWithNav := func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}
	confirm := func() {
		result.AutoLabelBlastHits = autoLabelHits
		result.UseUniProt = useUniProt
		result.UseInterPro = useInterPro
		result.InterProSettings = InterProConservedRegionSettings{
			CompareWithQuery:       settings.CompareWithQuery,
			UsePfamAccession:       settings.UsePfamAccession,
			UseInterProAccession:   settings.UseInterProAccession,
			UseSignatureAccession:  settings.UseSignatureAccession,
			UseEntryType:           settings.UseEntryType,
			UseEntryName:           settings.UseEntryName,
			UseCoverage:            settings.UseCoverage,
			UseMatchRegions:        settings.UseMatchRegions,
			PresentMinCoverage:     settings.PresentMinCoverage,
			PartialMinCoverage:     settings.PartialMinCoverage,
			PresentMinMatchedItems: settings.PresentMinMatchedItems,
			PartialMinMatchedItems: settings.PartialMinMatchedItems,
		}
		result.MotifChecker = model.MotifCheckerSettings{Enabled: useMotifChecker, Motifs: strings.TrimSpace(motifInput.GetText())}
		app.Stop()
	}

	interProControls := []tview.Primitive{interProBox, compareInterProBox}
	motifControls := []tview.Primitive{motifBox, motifInput}
	topIndex := 0
	interProIndex := 0
	motifIndex := 0
	setTopFocus := func(index int) {
		if index < 0 {
			index = 3
		}
		if index > 3 {
			index = 0
		}
		topIndex = index
		setFocusBorder(autoLabelBox.Box, topIndex == 0)
		setFocusBorder(uniProtBox.Box, topIndex == 1)
		setFocusBorder(interProModule.Box, topIndex == 2)
		setFocusBorder(motifModule.Box, topIndex == 3)
		if topIndex == 0 {
			app.SetFocus(autoLabelBox)
			return
		}
		if topIndex == 1 {
			app.SetFocus(uniProtBox)
			return
		}
		if interProIndex < 0 {
			interProIndex = 0
		}
		if interProIndex >= len(interProControls) {
			interProIndex = len(interProControls) - 1
		}
		if topIndex == 2 {
			app.SetFocus(interProControls[interProIndex])
		} else {
			if motifIndex < 0 || motifIndex >= len(motifControls) {
				motifIndex = 0
			}
			app.SetFocus(motifControls[motifIndex])
		}
	}
	setInterProFocus := func(index int) {
		if len(interProControls) == 0 {
			return
		}
		if index < 0 {
			index = len(interProControls) - 1
		}
		if index >= len(interProControls) {
			index = 0
		}
		interProIndex = index
		setTopFocus(2)
	}
	setMotifFocus := func(index int) {
		if len(motifControls) == 0 {
			return
		}
		if index < 0 {
			index = len(motifControls) - 1
		}
		if index >= len(motifControls) {
			index = 0
		}
		motifIndex = index
		setTopFocus(3)
	}
	syncFocusFromApp := func() {
		current := app.GetFocus()
		if current == autoLabelBox {
			topIndex = 0
			setFocusBorder(autoLabelBox.Box, true)
			setFocusBorder(uniProtBox.Box, false)
			setFocusBorder(interProModule.Box, false)
			setFocusBorder(motifModule.Box, false)
			return
		}
		if current == uniProtBox {
			topIndex = 1
			setFocusBorder(autoLabelBox.Box, false)
			setFocusBorder(uniProtBox.Box, true)
			setFocusBorder(interProModule.Box, false)
			setFocusBorder(motifModule.Box, false)
			return
		}
		for i, primitive := range interProControls {
			if current == primitive {
				topIndex = 2
				interProIndex = i
				setFocusBorder(autoLabelBox.Box, false)
				setFocusBorder(uniProtBox.Box, false)
				setFocusBorder(interProModule.Box, true)
				setFocusBorder(motifModule.Box, false)
				return
			}
		}
		for i, primitive := range motifControls {
			if current == primitive {
				topIndex = 3
				motifIndex = i
				setFocusBorder(autoLabelBox.Box, false)
				setFocusBorder(uniProtBox.Box, false)
				setFocusBorder(interProModule.Box, false)
				setFocusBorder(motifModule.Box, true)
				return
			}
		}
	}
	toggleFocused := func() bool {
		if topIndex == 0 {
			autoLabelBox.toggleChecked()
			return true
		}
		if topIndex == 1 {
			uniProtBox.toggleChecked()
			return true
		}
		if topIndex == 2 && interProIndex >= 0 && interProIndex < len(interProControls) {
			if box, ok := interProControls[interProIndex].(*checkboxModule); ok {
				box.toggleChecked()
				return true
			}
		}
		if topIndex == 3 && motifIndex == 0 {
			if box, ok := motifControls[0].(*checkboxModule); ok {
				box.toggleChecked()
				return true
			}
		}
		return false
	}
	showHelp := func() {
		topic := helpTopicMotifChecker
		if topIndex == 2 {
			topic = helpTopicExternalReferences
		}
		_ = openOnlineHelp(topic)
	}

	modalBody := newButtonFlex()
	modalBody.SetBorder(true)
	modalBody.SetTitle(" " + trimColon(page.Title) + " ")
	modalBody.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(modalBody.Box, true)
	attachFocusBorder(modalBody.Box)
	if strings.TrimSpace(page.Message) != "" {
		modalBody.AddItem(textBlock(page.Message), 3, 0, false)
	}
	modalBody.AddItem(autoLabelBox, 3, 0, true)
	modalBody.AddItem(uniProtBox, 3, 0, true)
	modalBody.AddItem(interProModule, externalReferenceInterProRows(), 0, true)
	modalBody.AddItem(motifModule, externalReferenceMotifRows(), 0, true)
	addButtonRow(modalBody, closeOnlyModalButtons([]buttonSpec{
		{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: pasteMotifs, Visible: true},
		{Label: ButtonHelp, Shortcut: ShortcutHelp, Action: showHelp, Visible: true},
	}, true, firstNonEmptyText(page.ConfirmText, ButtonApply), "Enter", func() { closeWithNav(NavBack) }, confirm))
	addHints(modalBody, []string{
		"Tab sections | Up/Down controls | Space toggle | Ctrl+V pastes motifs | Enter apply | F1 help",
	})

	messageHeight := 0
	if strings.TrimSpace(page.Message) != "" {
		messageHeight = 3
	}
	externalReferenceHeight := externalReferenceModalHeight(messageHeight)
	mainRoot = infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), modalBody, 118, externalReferenceHeight)
	setPageRoot(app, mainRoot)
	setTopFocus(0)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		syncFocusFromApp()
		if shortcutMatchesEvent(ShortcutHelp, event) {
			showHelp()
			return nil
		}
		if shortcutMatchesEvent(ShortcutPaste, event) {
			pasteMotifs()
			return nil
		}
		if topIndex == 2 {
			if input, ok := interProControls[interProIndex].(*tview.InputField); ok && inputFieldEditKey(event) {
				deliverInputFieldKey(input, event, app)
				return nil
			}
		}
		if topIndex == 3 && motifIndex == 1 {
			if input, ok := motifControls[1].(*tview.InputField); ok && event.Key() != tcell.KeyUp && event.Key() != tcell.KeyDown && inputFieldEditKey(event) {
				deliverInputFieldKey(input, event, app)
				return nil
			}
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				closeWithNav(NavBack)
				return nil
			}
		case tcell.KeyTab:
			setTopFocus(topIndex + 1)
			return nil
		case tcell.KeyBacktab:
			setTopFocus(topIndex - 1)
			return nil
		case tcell.KeyEnter:
			if topIndex == 0 {
				setTopFocus(1)
			} else if topIndex == 1 {
				setTopFocus(2)
			} else if topIndex == 2 {
				setTopFocus(3)
			} else if topIndex == 3 && motifIndex == 0 {
				motifIndex = 1
				setTopFocus(3)
			} else {
				confirm()
			}
			return nil
		case tcell.KeyUp:
			if topIndex == 2 {
				setInterProFocus(interProIndex - 1)
				return nil
			}
			if topIndex == 3 {
				setMotifFocus(motifIndex - 1)
				return nil
			}
		case tcell.KeyDown:
			if topIndex == 2 {
				setInterProFocus(interProIndex + 1)
				return nil
			}
			if topIndex == 3 {
				setMotifFocus(motifIndex + 1)
				return nil
			}
		case tcell.KeyRune:
			if event.Rune() == ' ' {
				if toggleFocused() {
					return nil
				}
			}
		}
		return event
	})
	if err := runApp(app); err != nil {
		return ExternalReferenceResult{}, err
	}
	return result, nil
}

func RunFamilyBlastModal(page FamilyBlastPage) (FamilyBlastResult, error) {
	app := newApp()
	var result FamilyBlastResult
	settings := normalizeTUIFamilyBlastSettings(page.Settings)
	validationVisible := false
	previewDirty := false
	var mainRoot tview.Primitive
	markSettingsChanged := func() {}

	enableBox := newCheckboxModule("Group related queries as one family result", func() bool { return settings.Enabled }, func() { settings.Enabled = !settings.Enabled; markSettingsChanged() })
	detectBox := newCheckboxModule("Detect families from query names automatically", func() bool { return settings.GroupByDetectedPrefix }, func() { settings.GroupByDetectedPrefix = !settings.GroupByDetectedPrefix; markSettingsChanged() })
	mergeAllBox := newCheckboxModule("Merge all queries into one family", func() bool { return settings.MergeAllQueries }, func() { settings.MergeAllQueries = !settings.MergeAllQueries; markSettingsChanged() })
	mergeBox := newCheckboxModule("Merge rows with the same target Gene ID", func() bool { return settings.MergeRowsByTarget }, func() { settings.MergeRowsByTarget = !settings.MergeRowsByTarget; markSettingsChanged() })
	bestBox := newCheckboxModule("When merging is on, keep only strictly stronger rows", func() bool { return settings.KeepBestHitPerTarget }, func() { settings.KeepBestHitPerTarget = !settings.KeepBestHitPerTarget; markSettingsChanged() })
	stripSpeciesBox := newCheckboxModule("Remove leading species-style prefix", func() bool { return settings.StripLeadingSpeciesPrefix }, func() {
		settings.StripLeadingSpeciesPrefix = !settings.StripLeadingSpeciesPrefix
		markSettingsChanged()
	})
	stripIndexBox := newCheckboxModule("Remove trailing member number", func() bool { return settings.StripTrailingQueryIndex }, func() { settings.StripTrailingQueryIndex = !settings.StripTrailingQueryIndex; markSettingsChanged() })
	stripAfterNumberBox := newCheckboxModule("Ignore suffix after a member number", func() bool { return settings.StripAfterNumberSuffix }, func() { settings.StripAfterNumberSuffix = !settings.StripAfterNumberSuffix; markSettingsChanged() })
	normalizePunctuationBox := newCheckboxModule("Treat punctuation as the same separator", func() bool { return settings.NormalizeInnerPunctuation }, func() {
		settings.NormalizeInnerPunctuation = !settings.NormalizeInnerPunctuation
		markSettingsChanged()
	})
	stripSubtypeBox := newCheckboxModule("Remove terminal subtype suffix", func() bool { return settings.StripTerminalSubtypeSuffix }, func() {
		settings.StripTerminalSubtypeSuffix = !settings.StripTerminalSubtypeSuffix
		markSettingsChanged()
	})
	keepSubgroupsBox := newCheckboxModule("Keep detected subgroups as separate families", func() bool { return settings.KeepDistinctQuerySubgroups }, func() {
		settings.KeepDistinctQuerySubgroups = !settings.KeepDistinctQuerySubgroups
		markSettingsChanged()
	})
	for _, box := range []*checkboxModule{enableBox, detectBox, mergeAllBox, mergeBox, bestBox, stripSpeciesBox, stripIndexBox, stripAfterNumberBox, normalizePunctuationBox, stripSubtypeBox, keepSubgroupsBox} {
		box.SetBorder(false)
	}
	minGroupInput := tview.NewInputField().SetLabel("minimum queries in a family ").SetText(settings.MinimumGroupSize).SetFieldWidth(8)
	rankingOrderInput := tview.NewInputField().SetText(settings.RankingTieBreakerOrder).SetFieldWidth(48)
	minGroupInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	minGroupInput.SetLabelColor(tview.Styles.PrimaryTextColor)
	minGroupInput.SetFieldBackgroundColor(colorPanel)
	rankingOrderInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	rankingOrderInput.SetLabelColor(tview.Styles.PrimaryTextColor)
	rankingOrderInput.SetFieldBackgroundColor(colorPanel)

	buildPreviewLines := func() []string {
		lines := make([]string, 0, len(page.Groups)*3+4)
		if note := strings.TrimSpace(page.PreviewNote); note != "" {
			lines = append(lines, note, "")
		}
		if len(page.Groups) == 0 {
			lines = append(lines, "No likely family groups were detected.")
		} else {
			totalQueries := 0
			for _, group := range page.Groups {
				totalQueries += group.Queries
			}
			lines = append(lines, fmt.Sprintf("%d family group(s), %d grouped query record(s).", len(page.Groups), totalQueries), "")
			for _, group := range page.Groups {
				members := compactFamilyBlastMembers(group.Members, group.Labels)
				lines = append(lines, fmt.Sprintf("%s (%d)", group.Name, group.Queries))
				if len(members) == 0 {
					lines = append(lines, "  (no members listed)")
					continue
				}
				for _, member := range members {
					lines = append(lines, "  - "+familyBlastPreviewMemberText(member))
				}
				lines = append(lines, "")
			}
		}
		if previewDirty {
			lines = append(lines, "", "[yellow::b]Preview needs Refresh. Customize groups must be configured again.[-::-]")
		}
		return lines
	}
	detectedModule := textPanel("Preview", strings.Join(buildPreviewLines(), "\n"))
	detectedModule.SetScrollable(true)
	settingsModule := newButtonFlex()
	settingsModule.SetBorder(true)
	settingsModule.SetTitle(" Family BLAST settings ")
	settingsModule.SetTitleAlign(tview.AlignCenter)
	settingsModule.AddItem(textBlock("Each query still runs its own BLAST job. Family BLAST can group related query members together, and optionally merge duplicate target rows inside each family."), 3, 0, false)
	settingsModule.AddItem(sectionHeader("Grouping"), 1, 0, false)
	for _, primitive := range []tview.Primitive{enableBox, detectBox, mergeAllBox, minGroupInput} {
		settingsModule.AddItem(primitive, 1, 0, primitive == minGroupInput)
	}
	settingsModule.AddItem(sectionHeader("Automatic family-name detection cleanup"), 1, 0, false)
	for _, primitive := range []tview.Primitive{stripSpeciesBox, normalizePunctuationBox, stripIndexBox, stripAfterNumberBox, stripSubtypeBox, keepSubgroupsBox} {
		settingsModule.AddItem(primitive, 1, 0, false)
	}
	settingsModule.AddItem(sectionHeader("Merging"), 1, 0, false)
	for _, primitive := range []tview.Primitive{mergeBox, bestBox} {
		settingsModule.AddItem(primitive, 1, 0, false)
	}
	settingsModule.AddItem(textBlock("Ranking fallback order (comma or Chinese comma separated)"), 1, 0, false)
	for _, primitive := range []tview.Primitive{rankingOrderInput} {
		settingsModule.AddItem(primitive, 1, 0, primitive == rankingOrderInput)
	}
	setFocusBorder(settingsModule.Box, true)
	attachFocusBorder(settingsModule.Box)

	controls := []tview.Primitive{enableBox, detectBox, mergeAllBox, minGroupInput, stripSpeciesBox, normalizePunctuationBox, stripIndexBox, stripAfterNumberBox, stripSubtypeBox, keepSubgroupsBox, mergeBox, bestBox, rankingOrderInput}
	detectBox.SetEnabled(func() bool { return settings.Enabled && !settings.MergeAllQueries })
	mergeAllBox.SetEnabled(func() bool { return settings.Enabled })
	cleanupEnabled := func() bool { return settings.Enabled && settings.GroupByDetectedPrefix && !settings.MergeAllQueries }
	for _, box := range []*checkboxModule{stripSpeciesBox, normalizePunctuationBox, stripIndexBox, stripAfterNumberBox, stripSubtypeBox, keepSubgroupsBox} {
		box.SetEnabled(cleanupEnabled)
	}
	mergeBox.SetEnabled(func() bool { return settings.Enabled })
	bestBox.SetEnabled(func() bool { return settings.Enabled && settings.MergeRowsByTarget })
	var actionButtons *buttonRowPrimitive
	minGroupEnabled := true
	rankingOrderEnabled := true
	updateDependencies := func() {
		minGroupEnabled = cleanupEnabled()
		rankingOrderEnabled = settings.Enabled && settings.MergeRowsByTarget && settings.KeepBestHitPerTarget
		minGroupInput.SetDisabled(!minGroupEnabled)
		rankingOrderInput.SetDisabled(!rankingOrderEnabled)
		if minGroupEnabled {
			minGroupInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
			minGroupInput.SetLabelColor(tview.Styles.PrimaryTextColor)
		} else {
			minGroupInput.SetFieldTextColor(colorMuted)
			minGroupInput.SetLabelColor(colorMuted)
		}
		if rankingOrderEnabled {
			rankingOrderInput.SetFieldTextColor(tview.Styles.PrimaryTextColor)
			rankingOrderInput.SetLabelColor(tview.Styles.PrimaryTextColor)
		} else {
			rankingOrderInput.SetFieldTextColor(colorMuted)
			rankingOrderInput.SetLabelColor(colorMuted)
		}
		if actionButtons != nil {
			for index := range actionButtons.buttons {
				if actionButtons.buttons[index].Label == "Customize groups" {
					actionButtons.buttons[index].Visible = settings.Enabled && !settings.MergeAllQueries
				}
			}
		}
	}
	markSettingsChanged = func() {
		previewDirty = true
		settings.CustomizeGroups = false
		detectedModule.SetText(strings.Join(buildPreviewLines(), "\n"))
		updateDependencies()
	}
	minGroupInput.SetChangedFunc(func(string) { markSettingsChanged() })
	rankingOrderInput.SetChangedFunc(func(string) { markSettingsChanged() })
	updateDependencies()
	focusIndex := 0
	setFocusAt := func(index int) {
		if index < 0 {
			index = len(controls) - 1
		}
		if index >= len(controls) {
			index = 0
		}
		focusIndex = index
		setFocusBorder(detectedModule.Box, false)
		setFocusBorder(settingsModule.Box, true)
		for _, primitive := range controls {
			if box := primitiveBox(primitive); box != nil {
				setFocusBorder(box, false)
			}
		}
		if box := primitiveBox(controls[focusIndex]); box != nil {
			setFocusBorder(box, true)
		}
		app.SetFocus(controls[focusIndex])
	}
	focusedInput := func() *tview.InputField {
		input, _ := app.GetFocus().(*tview.InputField)
		return input
	}
	toggleFocused := func() bool {
		if box, ok := app.GetFocus().(*checkboxModule); ok {
			box.toggleChecked()
			return true
		}
		return false
	}
	closeWithNav := func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}
	showValidationError := func(string) {}
	validateRanking := func() bool {
		if _, err := model.ParseFamilyBlastRanking(rankingOrderInput.GetText()); err != nil {
			showValidationError("The ranking fallback order is invalid:\n\n" + err.Error() + "\n\nOpen Help (F1) for the column-number and status-order tables.")
			return false
		}
		return true
	}
	pasteStatus := newPasteStatus(func() { app.SetFocus(rankingOrderInput) })
	pasteRanking := func() { runInputFieldPaste(app, rankingOrderInput, pasteStatus) }
	captureSettingsWithCustomize := func(customizeGroups bool) FamilyBlastSettings {
		return FamilyBlastSettings{
			Enabled:                    settings.Enabled,
			GroupByDetectedPrefix:      settings.GroupByDetectedPrefix,
			MergeAllQueries:            settings.MergeAllQueries,
			MergeRowsByTarget:          settings.MergeRowsByTarget,
			KeepBestHitPerTarget:       settings.KeepBestHitPerTarget,
			PrependOnlyFirstQuery:      settings.PrependOnlyFirstQuery,
			CustomizeGroups:            customizeGroups,
			MinimumGroupSize:           minGroupInput.GetText(),
			StripLeadingSpeciesPrefix:  settings.StripLeadingSpeciesPrefix,
			StripTrailingQueryIndex:    settings.StripTrailingQueryIndex,
			StripAfterNumberSuffix:     settings.StripAfterNumberSuffix,
			NormalizeInnerPunctuation:  settings.NormalizeInnerPunctuation,
			StripTerminalSubtypeSuffix: settings.StripTerminalSubtypeSuffix,
			KeepDistinctQuerySubgroups: settings.KeepDistinctQuerySubgroups,
			RankingTieBreakerOrder:     rankingOrderInput.GetText(),
		}
	}
	confirm := func() {
		if !validateRanking() {
			return
		}
		result.Settings = captureSettingsWithCustomize(false)
		app.Stop()
	}
	captureSettings := func() FamilyBlastSettings {
		return captureSettingsWithCustomize(false)
	}
	customizeGroups := func() {
		if settings.MergeAllQueries || !settings.Enabled || !validateRanking() {
			return
		}
		result.Settings = captureSettingsWithCustomize(true)
		result.Nav = NavCustomizeGroups
		app.Stop()
	}

	showHelp := func() {
		_ = openOnlineHelp(helpTopicFamilyBlast)
	}

	body := newButtonFlex()
	body.SetBorder(true)
	body.SetTitle(" " + trimColon(page.Title) + " ")
	body.SetTitleAlign(tview.AlignCenter)
	messageHeight := 0
	if strings.TrimSpace(page.Message) != "" {
		messageHeight = 3
		body.AddItem(textBlock(page.Message), messageHeight, 0, false)
	}
	referenceHeight := 0
	if strings.TrimSpace(page.Reference) != "" {
		referenceHeight = 3
		body.AddItem(textBlock(page.Reference), referenceHeight, 0, false)
	}
	contentRow := tview.NewFlex().
		AddItem(detectedModule, 44, 0, false).
		AddItem(settingsModule, 0, 1, true)
	body.AddItem(contentRow, 0, 1, true)
	actionButtons = closeOnlyModalButtons([]buttonSpec{
		buttonSpec{Label: ButtonHelp, Shortcut: ShortcutHelp, Action: showHelp, Visible: true},
		buttonSpec{Label: "Refresh", Shortcut: ShortcutRefresh, Action: func() {
			result.Settings = captureSettings()
			result.Nav = NavRefresh
			app.Stop()
		}, Visible: true},
		buttonSpec{Label: "Customize groups", Shortcut: "Ctrl+G", Action: customizeGroups, Visible: true, Primary: true},
		buttonSpec{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: pasteRanking, Visible: true},
	}, true, firstNonEmptyText(page.ConfirmText, ButtonApply), ShortcutApply, func() { closeWithNav(NavBack) }, confirm)
	updateDependencies()
	addButtonRow(body, actionButtons)
	addHints(body, []string{"Up/Down options | Space toggle | F5 refresh | Ctrl+G groups | Ctrl+V paste ranking | Enter apply | F1 help"})

	buttonHeight := 1
	if actionButtons != nil {
		buttonHeight = actionButtons.requiredHeight(132)
	}
	hintsHeight := 1
	bodyBorderHeight := 2
	framePaddingHeight := 4
	settingsRows := 3 + 1 + 4 + 1 + 7 + 1 + 4
	contentRows := maxInt(18, settingsRows+2)
	height := modalHeightForContent(messageHeight+referenceHeight+buttonHeight+hintsHeight+bodyBorderHeight+framePaddingHeight+contentRows, 34, 48)
	mainRoot = infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), body, 144, height)
	showValidationError = func(message string) {
		validationVisible = true
		modalBody := newButtonFlex()
		modalBody.AddItem(textPanel("Invalid ranking order", message).SetScrollable(true), 0, 1, true)
		closeValidation := func() {
			validationVisible = false
			setPageRoot(app, mainRoot)
			app.SetFocus(rankingOrderInput)
		}
		addButtonRow(modalBody, closeOnlyModalButtons(nil, true, ButtonOK, "Enter", closeValidation, closeValidation))
		setPageRoot(app, overlayRootOn(mainRoot, modalBody, 82, 15))
		app.SetFocus(modalBody)
	}
	setPageRoot(app, mainRoot)
	setFocusAt(focusIndex)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if validationVisible {
			if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyEnter {
				validationVisible = false
				setPageRoot(app, mainRoot)
				app.SetFocus(rankingOrderInput)
			}
			return nil
		}
		if shortcutMatchesEvent(ShortcutHelp, event) {
			showHelp()
			return nil
		}
		if shortcutMatchesEvent(ShortcutRefresh, event) {
			result.Settings = captureSettings()
			result.Nav = NavRefresh
			app.Stop()
			return nil
		}
		if shortcutMatchesEvent("Ctrl+G", event) {
			customizeGroups()
			return nil
		}
		if shortcutMatchesEvent(ShortcutPaste, event) {
			pasteRanking()
			return nil
		}
		if input := focusedInput(); input != nil && inputFieldEditKey(event) {
			deliverInputFieldKey(input, event, app)
			return nil
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				closeWithNav(NavBack)
				return nil
			}
		case tcell.KeyUp:
			setFocusAt(focusIndex - 1)
			return nil
		case tcell.KeyDown:
			setFocusAt(focusIndex + 1)
			return nil
		case tcell.KeyTab:
			setFocusAt(focusIndex + 1)
			return nil
		case tcell.KeyBacktab:
			setFocusAt(focusIndex - 1)
			return nil
		case tcell.KeyEnter:
			confirm()
			return nil
		case tcell.KeyRune:
			if event.Rune() == ' ' && toggleFocused() {
				return nil
			}
		}
		return event
	})
	if err := runApp(app); err != nil {
		return FamilyBlastResult{}, err
	}
	return result, nil
}

func compactFamilyBlastGroupLabels(labels []string) []string {
	out := make([]string, 0, len(labels))
	seen := make(map[string]struct{}, len(labels))
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, label)
	}
	return out
}

func compactFamilyBlastMembers(members []FamilyBlastMember, fallbackLabels []string) []FamilyBlastMember {
	out := make([]FamilyBlastMember, 0, maxInt(len(members), len(fallbackLabels)))
	seen := make(map[string]struct{}, maxInt(len(members), len(fallbackLabels)))
	add := func(member FamilyBlastMember) {
		member.LabelName = strings.TrimSpace(member.LabelName)
		member.ProteinID = strings.TrimSpace(member.ProteinID)
		member.OriginalLabelName = strings.TrimSpace(member.OriginalLabelName)
		member.SourceKey = strings.TrimSpace(member.SourceKey)
		if member.LabelName == "" {
			return
		}
		if member.OriginalLabelName == "" {
			member.OriginalLabelName = member.LabelName
		}
		if member.SourceKey == "" {
			member.SourceKey = firstNonEmptyText(member.ProteinID, member.OriginalLabelName, member.LabelName)
		}
		member.Aliases = compactFamilyBlastGroupLabels(append(member.Aliases, member.LabelName))
		key := strings.ToLower(firstNonEmptyText(member.SourceKey, member.ProteinID, member.OriginalLabelName, member.LabelName))
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, member)
	}
	for _, member := range members {
		add(member)
	}
	if len(out) == 0 {
		for _, label := range compactFamilyBlastGroupLabels(fallbackLabels) {
			add(FamilyBlastMember{
				LabelName:         label,
				OriginalLabelName: label,
				SourceKey:         label,
				Aliases:           []string{label},
			})
		}
	}
	return out
}

func groupsToCustomGroups(groups []FamilyBlastGroup) []FamilyBlastCustomGroup {
	out := make([]FamilyBlastCustomGroup, 0, len(groups))
	for _, group := range groups {
		members := compactFamilyBlastMembers(group.Members, group.Labels)
		labels := make([]string, 0, len(members))
		for _, member := range members {
			labels = append(labels, member.LabelName)
		}
		out = append(out, FamilyBlastCustomGroup{
			Name:    strings.TrimSpace(group.Name),
			Labels:  labels,
			Members: members,
		})
	}
	return out
}

func familyBlastMemberDisplay(member FamilyBlastMember) (string, string) {
	label := strings.TrimSpace(member.LabelName)
	if label == "" {
		label = "(unnamed)"
	}
	proteinID := strings.TrimSpace(member.ProteinID)
	if proteinID == "" {
		return label, ""
	}
	return label, "[" + proteinID + "]"
}

func familyBlastMemberInlineDisplay(member FamilyBlastMember) string {
	label := strings.TrimSpace(member.LabelName)
	if label == "" {
		label = "(unnamed)"
	}
	proteinID := strings.TrimSpace(member.ProteinID)
	if proteinID == "" {
		return tview.Escape(label)
	}
	return tview.Escape(label) + " [white][" + tview.Escape(proteinID) + "][-]"
}

func familyBlastPreviewMemberText(member FamilyBlastMember) string {
	return familyBlastMemberInlineDisplay(member)
}

func visibleTreeNodes(root *tview.TreeNode) []*tview.TreeNode {
	out := make([]*tview.TreeNode, 0, 16)
	var walk func(node *tview.TreeNode)
	walk = func(node *tview.TreeNode) {
		if node == nil {
			return
		}
		if node.GetReference() != nil {
			out = append(out, node)
		}
		if !node.IsExpanded() {
			return
		}
		for _, child := range node.GetChildren() {
			walk(child)
		}
	}
	walk(root)
	return out
}

func familyGroupUngroupedLabels(groups []FamilyBlastGroup) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0)
	for _, group := range groups {
		for _, label := range compactFamilyBlastGroupLabels(group.Labels) {
			key := strings.ToLower(strings.TrimSpace(label))
			if key == "" {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, label)
		}
	}
	return out
}

func familyBlastMemberKey(member FamilyBlastMember) string {
	return strings.ToLower(firstNonEmptyText(member.SourceKey, member.ProteinID, member.OriginalLabelName, member.LabelName))
}

func sortFamilyBlastMembersStable(members []FamilyBlastMember) {
	sort.SliceStable(members, func(i, j int) bool {
		left := strings.ToLower(firstNonEmptyText(members[i].LabelName, members[i].ProteinID))
		right := strings.ToLower(firstNonEmptyText(members[j].LabelName, members[j].ProteinID))
		return left < right
	})
}

type familyBlastCustomizeModal struct {
	app                      *tview.Application
	root                     tview.Primitive
	groupedList              *tview.List
	rightList                *tview.List
	chooseGroupOverlayHeight int
}

func buildFamilyBlastCustomizeModal(page FamilyBlastCustomizePage, app *tview.Application, result *FamilyBlastResult) *familyBlastCustomizeModal {
	modal := &familyBlastCustomizeModal{app: app}
	var mainRoot tview.Primitive

	type editableGroup struct {
		Name    string
		Members []FamilyBlastMember
	}
	type groupedListRef struct {
		Group    int
		Member   int
		IsGroup  bool
		MemberID string
	}

	groups := make([]editableGroup, 0, len(page.Groups))
	for _, group := range page.Groups {
		members := compactFamilyBlastMembers(group.Members, group.Labels)
		sortFamilyBlastMembersStable(members)
		groups = append(groups, editableGroup{
			Name:    strings.TrimSpace(group.Name),
			Members: members,
		})
	}
	ungrouped := compactFamilyBlastMembers(page.UngroupedMembers, page.Ungrouped)
	sortFamilyBlastMembersStable(ungrouped)
	activePane := 0
	selectedGroup := 0
	selectedGroupedMemberID := ""
	selectedUngrouped := 0
	statusLine := ""
	groupedRows := make([]groupedListRef, 0, 16)

	type customizeModalState struct {
		activePane              int
		groupedCurrent          int
		rightCurrent            int
		selectedGroup           int
		selectedGroupedMemberID string
		selectedUngrouped       int
	}
	type customizeOverlay struct {
		root    tview.Primitive
		capture inputCaptureFunc
		restore func()
		focus   tview.Primitive
	}
	modalStack := make([]customizeOverlay, 0, 2)
	var refreshGroupedList func()
	var refreshRightList func()
	var refreshStatus func()
	var applyGroupedSelection func(index int)

	groupedList := tview.NewList()
	groupedList.SetBorder(true).SetTitle(" Grouped items ").SetTitleAlign(tview.AlignCenter)
	groupedList.ShowSecondaryText(false)
	groupedList.SetMainTextColor(tview.Styles.PrimaryTextColor)
	groupedList.SetSelectedFocusOnly(true)
	groupedList.SetSelectedTextColor(colorActionText)
	groupedList.SetSelectedBackgroundColor(colorAction)
	setFocusBorder(groupedList.Box, true)

	rightList := tview.NewList()
	rightList.SetBorder(true).SetTitle(" Ungrouped items ").SetTitleAlign(tview.AlignCenter)
	rightList.ShowSecondaryText(false)
	rightList.SetMainTextColor(tview.Styles.PrimaryTextColor)
	rightList.SetSelectedFocusOnly(true)
	rightList.SetSelectedTextColor(colorActionText)
	rightList.SetSelectedBackgroundColor(colorAction)
	setFocusBorder(rightList.Box, false)

	statusView := hintView("")

	setActivePane := func(index int) {
		if index < 0 || index > 1 {
			index = 0
		}
		activePane = index
		setFocusBorder(groupedList.Box, index == 0)
		setFocusBorder(rightList.Box, index == 1)
		groupedList.SetSelectedFocusOnly(index != 0)
		rightList.SetSelectedFocusOnly(index != 1)
	}

	setPaneFocus := func(index int) {
		setActivePane(index)
		if index == 0 {
			app.SetFocus(groupedList)
			return
		}
		app.SetFocus(rightList)
	}
	moveListSelection := func(list *tview.List, delta int) {
		if list == nil {
			return
		}
		count := list.GetItemCount()
		if count <= 0 {
			return
		}
		index := list.GetCurrentItem() + delta
		if index < 0 {
			index = 0
		}
		if index >= count {
			index = count - 1
		}
		list.SetCurrentItem(index)
	}
	setListSelection := func(list *tview.List, index int) {
		if list == nil {
			return
		}
		count := list.GetItemCount()
		if count <= 0 {
			return
		}
		if index < 0 {
			index = 0
		}
		if index >= count {
			index = count - 1
		}
		list.SetCurrentItem(index)
	}
	activeList := func() *tview.List {
		if activePane == 1 {
			return rightList
		}
		return groupedList
	}
	captureMainState := func() customizeModalState {
		return customizeModalState{
			activePane:              activePane,
			groupedCurrent:          groupedList.GetCurrentItem(),
			rightCurrent:            rightList.GetCurrentItem(),
			selectedGroup:           selectedGroup,
			selectedGroupedMemberID: selectedGroupedMemberID,
			selectedUngrouped:       selectedUngrouped,
		}
	}
	restoreMainState := func(state customizeModalState) {
		selectedGroup = state.selectedGroup
		selectedGroupedMemberID = state.selectedGroupedMemberID
		selectedUngrouped = state.selectedUngrouped
		refreshGroupedList()
		refreshRightList()
		setListSelection(groupedList, state.groupedCurrent)
		setListSelection(rightList, state.rightCurrent)
		if state.groupedCurrent >= 0 && state.groupedCurrent < len(groupedRows) {
			applyGroupedSelection(state.groupedCurrent)
		}
		setPaneFocus(state.activePane)
	}
	currentRoot := func() tview.Primitive {
		if len(modalStack) == 0 {
			return mainRoot
		}
		return modalStack[len(modalStack)-1].root
	}
	showStackedModal := func(box tview.Primitive, width int, height int, focus tview.Primitive, capture inputCaptureFunc, restore func()) {
		base := currentRoot()
		root := overlayRootOn(base, box, width, height)
		modalStack = append(modalStack, customizeOverlay{
			root:    root,
			capture: capture,
			restore: restore,
			focus:   focus,
		})
		setPageRoot(app, root)
		if focus != nil {
			app.SetFocus(focus)
		}
	}
	closeTopModal := func() {
		if len(modalStack) == 0 {
			return
		}
		top := modalStack[len(modalStack)-1]
		modalStack = modalStack[:len(modalStack)-1]
		setPageRoot(app, currentRoot())
		if top.restore != nil {
			top.restore()
		} else if len(modalStack) > 0 && modalStack[len(modalStack)-1].focus != nil {
			app.SetFocus(modalStack[len(modalStack)-1].focus)
		} else {
			setPaneFocus(activePane)
		}
	}
	handleButtonShortcut := func(row *buttonRowPrimitive, event *tcell.EventKey) bool {
		if row == nil || event == nil {
			return false
		}
		for _, button := range row.buttons {
			if !button.Visible || button.Action == nil || strings.TrimSpace(button.Shortcut) == "" {
				continue
			}
			if shortcutMatchesEvent(button.Shortcut, event) {
				button.Action()
				return true
			}
		}
		return false
	}
	showSmallStatusModal := func(title string, messageText string) {
		body := newButtonFlex()
		body.SetBorder(true)
		body.SetTitle(" " + trimColon(title) + " ")
		body.SetTitleAlign(tview.AlignCenter)
		body.AddItem(textBlock(messageText), 0, 1, false)
		closeModal := func() {
			closeTopModal()
		}
		addButtonRow(body, buttonRow(
			buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeModal, Visible: true},
			buttonSpec{Label: ButtonOK, Shortcut: ShortcutApply, Action: closeModal, Visible: true, Primary: true},
		))
		capture := func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape, tcell.KeyEnter:
				closeModal()
				return nil
			default:
				return nil
			}
		}
		showStackedModal(body, 58, 8, body, capture, func() {
			if len(modalStack) > 0 && modalStack[len(modalStack)-1].focus != nil {
				app.SetFocus(modalStack[len(modalStack)-1].focus)
				return
			}
			setPaneFocus(activePane)
		})
	}

	applyGroupedSelection = func(index int) {
		if index < 0 || index >= len(groupedRows) {
			if len(groups) == 0 {
				selectedGroup = 0
			}
			selectedGroupedMemberID = ""
			return
		}
		ref := groupedRows[index]
		selectedGroup = ref.Group
		if ref.IsGroup {
			selectedGroupedMemberID = ""
			return
		}
		selectedGroupedMemberID = ref.MemberID
	}

	selectedGroupIndex := func() int {
		if len(groups) == 0 {
			return -1
		}
		if selectedGroup < 0 {
			selectedGroup = 0
		}
		if selectedGroup >= len(groups) {
			selectedGroup = len(groups) - 1
		}
		return selectedGroup
	}
	selectedUngroupedMember := func() (FamilyBlastMember, bool) {
		if len(ungrouped) == 0 {
			return FamilyBlastMember{}, false
		}
		if selectedUngrouped < 0 {
			selectedUngrouped = 0
		}
		if selectedUngrouped >= len(ungrouped) {
			selectedUngrouped = len(ungrouped) - 1
		}
		return ungrouped[selectedUngrouped], true
	}
	removeUngroupedAt := func(index int) (FamilyBlastMember, bool) {
		if index < 0 || index >= len(ungrouped) {
			return FamilyBlastMember{}, false
		}
		value := ungrouped[index]
		ungrouped = append(ungrouped[:index], ungrouped[index+1:]...)
		if selectedUngrouped >= len(ungrouped) && len(ungrouped) > 0 {
			selectedUngrouped = len(ungrouped) - 1
		}
		return value, true
	}
	removeGroupMember := func(groupIndex int, memberID string) (FamilyBlastMember, bool) {
		if groupIndex < 0 || groupIndex >= len(groups) {
			return FamilyBlastMember{}, false
		}
		for i, existing := range groups[groupIndex].Members {
			if familyBlastMemberKey(existing) == strings.ToLower(strings.TrimSpace(memberID)) {
				groups[groupIndex].Members = append(groups[groupIndex].Members[:i], groups[groupIndex].Members[i+1:]...)
				return existing, true
			}
		}
		return FamilyBlastMember{}, false
	}
	moveSelectedUngroupedToGroup := func(groupIndex int) {
		member, ok := selectedUngroupedMember()
		if !ok || groupIndex < 0 || groupIndex >= len(groups) {
			return
		}
		removeUngroupedAt(selectedUngrouped)
		groups[groupIndex].Members = append(groups[groupIndex].Members, member)
		sortFamilyBlastMembersStable(groups[groupIndex].Members)
		statusLine = fmt.Sprintf("Added %s to %s.", member.LabelName, groups[groupIndex].Name)
		selectedGroup = groupIndex
		selectedGroupedMemberID = familyBlastMemberKey(member)
		refreshGroupedList()
		refreshRightList()
		refreshStatus()
	}
	moveMemberOutOfGroup := func(groupIndex int, memberID string) {
		member, ok := removeGroupMember(groupIndex, memberID)
		if !ok {
			return
		}
		ungrouped = append(ungrouped, member)
		sortFamilyBlastMembersStable(ungrouped)
		statusLine = fmt.Sprintf("Removed %s from %s.", member.LabelName, groups[groupIndex].Name)
		selectedGroup = groupIndex
		selectedGroupedMemberID = ""
		refreshGroupedList()
		refreshRightList()
		refreshStatus()
	}
	deleteGroup := func(groupIndex int) {
		if groupIndex < 0 || groupIndex >= len(groups) {
			return
		}
		ungrouped = append(ungrouped, groups[groupIndex].Members...)
		sortFamilyBlastMembersStable(ungrouped)
		statusLine = fmt.Sprintf("Deleted group %s.", groups[groupIndex].Name)
		groups = append(groups[:groupIndex], groups[groupIndex+1:]...)
		if selectedGroup >= len(groups) && len(groups) > 0 {
			selectedGroup = len(groups) - 1
		}
		selectedGroupedMemberID = ""
		refreshGroupedList()
		refreshRightList()
		refreshStatus()
	}
	showNameInputModal := func(title string, confirmLabel string, initial string, onConfirm func(string) string) {
		parentState := captureMainState()
		input := newNameInputField(initial)
		message := hintView("")
		pasteStatus := newPasteStatus(func() { app.SetFocus(input) })
		closeModal := func() {
			closeTopModal()
		}
		confirmModal := func() {
			if msg := onConfirm(strings.TrimSpace(input.GetText())); msg != "" {
				message.SetText(msg)
				return
			}
			closeModal()
		}
		paste := func() {
			runInputFieldPaste(app, input, pasteStatus)
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" " + trimColon(title) + " ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(input, 1, 0, true)
		box.AddItem(message, 1, 0, false)
		box.AddItem(pasteStatus.view, 1, 0, false)
		buttons := modalButtons([]buttonSpec{
			{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeModal, Visible: true},
			{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: true},
		}, true, confirmLabel, ShortcutApply, func(NavAction) {}, confirmModal)
		addButtonRow(box, buttons)
		showStackedModal(box, renameDialogWidth, renameDialogHeight, input, singleLineInputCapture(app, buttons, input), func() {
			restoreMainState(parentState)
		})
	}
	createGroup := func() {
		showNameInputModal("New group", "Create", "", func(name string) string {
			if name == "" {
				return "Enter a group name."
			}
			for _, group := range groups {
				if strings.EqualFold(group.Name, name) {
					return "That group name already exists."
				}
			}
			groups = append(groups, editableGroup{Name: name})
			selectedGroup = len(groups) - 1
			statusLine = fmt.Sprintf("Created group %s.", name)
			selectedGroupedMemberID = ""
			refreshGroupedList()
			refreshStatus()
			return ""
		})
	}
	renameSelected := func() {
		if activePane == 0 {
			index := groupedList.GetCurrentItem()
			if index < 0 || index >= len(groupedRows) {
				return
			}
			ref := groupedRows[index]
			if ref.IsGroup {
				if ref.Group < 0 || ref.Group >= len(groups) {
					return
				}
				showNameInputModal("Rename group", "Rename", groups[ref.Group].Name, func(name string) string {
					if name == "" {
						return "Enter a group name."
					}
					for gi, group := range groups {
						if gi != ref.Group && strings.EqualFold(group.Name, name) {
							return "That group name already exists."
						}
					}
					groups[ref.Group].Name = name
					statusLine = fmt.Sprintf("Renamed group to %s.", name)
					refreshGroupedList()
					refreshStatus()
					return ""
				})
				return
			}
			if ref.Group < 0 || ref.Group >= len(groups) || ref.Member < 0 || ref.Member >= len(groups[ref.Group].Members) {
				return
			}
			showNameInputModal("Rename item symbol name", "Rename", groups[ref.Group].Members[ref.Member].LabelName, func(name string) string {
				if name == "" {
					return "Enter a symbol name."
				}
				groups[ref.Group].Members[ref.Member].LabelName = name
				groups[ref.Group].Members[ref.Member].Aliases = compactFamilyBlastGroupLabels(append(groups[ref.Group].Members[ref.Member].Aliases, name))
				selectedGroupedMemberID = familyBlastMemberKey(groups[ref.Group].Members[ref.Member])
				statusLine = fmt.Sprintf("Renamed item to %s.", name)
				refreshGroupedList()
				refreshStatus()
				return ""
			})
			return
		}
		member, ok := selectedUngroupedMember()
		if !ok {
			return
		}
		showNameInputModal("Rename item symbol name", "Rename", member.LabelName, func(name string) string {
			if name == "" {
				return "Enter a symbol name."
			}
			ungrouped[selectedUngrouped].LabelName = name
			ungrouped[selectedUngrouped].Aliases = compactFamilyBlastGroupLabels(append(ungrouped[selectedUngrouped].Aliases, name))
			statusLine = fmt.Sprintf("Renamed item to %s.", name)
			refreshRightList()
			refreshStatus()
			return ""
		})
	}
	showChooseGroupModal := func(member FamilyBlastMember) {
		if strings.TrimSpace(member.LabelName) == "" || len(groups) == 0 {
			statusLine = "Create a group first."
			refreshStatus()
			return
		}
		parentState := captureMainState()
		list := tview.NewList()
		list.ShowSecondaryText(false)
		list.SetSelectedTextColor(tcell.ColorBlack)
		list.SetSelectedBackgroundColor(tcell.ColorWhite)
		list.SetSelectedFocusOnly(false)
		list.SetBorder(true).SetTitle(" Choose target group ").SetTitleAlign(tview.AlignCenter)
		for _, group := range groups {
			list.AddItem(fmt.Sprintf("%s (%d)", group.Name, len(group.Members)), "", 0, nil)
		}
		if idx := selectedGroupIndex(); idx >= 0 {
			list.SetCurrentItem(idx)
		}
		closeModal := func() {
			closeTopModal()
		}
		applyMove := func() {
			index := list.GetCurrentItem()
			if index < 0 || index >= len(groups) {
				return
			}
			key := familyBlastMemberKey(member)
			for ui, candidate := range ungrouped {
				if familyBlastMemberKey(candidate) == key {
					selectedUngrouped = ui
					break
				}
			}
			moveSelectedUngroupedToGroup(index)
		}
		confirmMove := func() {
			applyMove()
			closeModal()
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Add to group ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Choose the destination group for the selected ungrouped item."), 2, 0, false)
		box.AddItem(list, 0, 1, true)
		buttons := modalButtons([]buttonSpec{
			{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeModal, Visible: true},
		}, true, "Add", ShortcutApply, func(NavAction) {}, confirmMove)
		addButtonRow(box, buttons)
		capture := func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			if handleButtonShortcut(buttons, event) {
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				closeModal()
				return nil
			case tcell.KeyEnter:
				if event.Modifiers()&tcell.ModCtrl != 0 {
					return nil
				}
				confirmMove()
				return nil
			}
			if handler := list.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		overlayHeight := minInt(36, maxInt(12, len(groups)+8))
		modal.chooseGroupOverlayHeight = overlayHeight
		showStackedModal(box, 60, overlayHeight, list, capture, func() {
			parentState.selectedUngrouped = selectedUngrouped
			restoreMainState(parentState)
		})
	}
	selectedItemMember := func() (FamilyBlastMember, func(FamilyBlastMember), bool) {
		if activePane == 0 {
			index := groupedList.GetCurrentItem()
			if index < 0 || index >= len(groupedRows) {
				return FamilyBlastMember{}, nil, false
			}
			ref := groupedRows[index]
			if ref.IsGroup || ref.Group < 0 || ref.Group >= len(groups) || ref.Member < 0 || ref.Member >= len(groups[ref.Group].Members) {
				return FamilyBlastMember{}, nil, false
			}
			return groups[ref.Group].Members[ref.Member], func(next FamilyBlastMember) {
				groups[ref.Group].Members[ref.Member] = next
				selectedGroupedMemberID = familyBlastMemberKey(next)
				refreshGroupedList()
				refreshStatus()
			}, true
		}
		if selectedUngrouped < 0 || selectedUngrouped >= len(ungrouped) {
			return FamilyBlastMember{}, nil, false
		}
		return ungrouped[selectedUngrouped], func(next FamilyBlastMember) {
			ungrouped[selectedUngrouped] = next
			refreshRightList()
			refreshStatus()
		}, true
	}
	showAliasModal := func() {
		member, updateMember, ok := selectedItemMember()
		if !ok {
			statusLine = "Select an item to view aliases."
			refreshStatus()
			return
		}
		parentState := captureMainState()
		aliases := compactFamilyBlastGroupLabels(member.Aliases)
		if len(aliases) == 0 {
			aliases = []string{member.LabelName}
		}
		list := tview.NewList()
		list.ShowSecondaryText(false)
		list.SetSelectedTextColor(tcell.ColorBlack)
		list.SetSelectedBackgroundColor(tcell.ColorWhite)
		list.SetSelectedFocusOnly(false)
		list.SetBorder(true).SetTitle(" Alias symbol names ").SetTitleAlign(tview.AlignCenter)
		for _, alias := range aliases {
			list.AddItem(alias, "", 0, nil)
		}
		closeModal := func() {
			closeTopModal()
		}
		selectedAlias := func() string {
			if len(aliases) == 0 {
				return ""
			}
			index := list.GetCurrentItem()
			if index < 0 {
				index = 0
			}
			if index >= len(aliases) {
				index = len(aliases) - 1
			}
			return aliases[index]
		}
		copyAlias := func() {
			alias := selectedAlias()
			if alias == "" {
				return
			}
			if err := writeClipboardText(alias); err != nil {
				statusLine = "Copy failed: " + err.Error()
				showSmallStatusModal("Copy failed", statusLine)
			} else {
				statusLine = "Copied alias symbol name."
			}
			refreshStatus()
		}
		setAliasAsLabel := func() {
			alias := selectedAlias()
			if alias == "" || updateMember == nil {
				return
			}
			member.LabelName = alias
			member.Aliases = compactFamilyBlastGroupLabels(append(member.Aliases, alias))
			updateMember(member)
			statusLine = fmt.Sprintf("Set symbol name to %s.", alias)
			refreshStatus()
			closeModal()
		}
		box := newButtonFlex()
		box.SetBorder(true)
		box.SetTitle(" Aliases ")
		box.SetTitleAlign(tview.AlignCenter)
		box.AddItem(textBlock("Choose an alias symbol name. Copy copies the selected alias; Set as symbol name fixes it as this item's symbol name."), 3, 0, false)
		box.AddItem(list, 0, 1, true)
		buttons := buttonRow(
			buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: closeModal, Visible: true},
			buttonSpec{Label: ButtonCopy, Shortcut: ShortcutCopy, Action: copyAlias, Visible: true},
			buttonSpec{Label: "Set as symbol name", Shortcut: "F2", Action: setAliasAsLabel, Visible: true, Primary: true},
		)
		addButtonRow(box, buttons)
		capture := func(event *tcell.EventKey) *tcell.EventKey {
			if event == nil {
				return nil
			}
			if handleButtonShortcut(buttons, event) {
				return nil
			}
			if isCopyShortcut(event) {
				copyAlias()
				return nil
			}
			if event.Key() == tcell.KeyF2 {
				setAliasAsLabel()
				return nil
			}
			switch event.Key() {
			case tcell.KeyEscape:
				closeModal()
				return nil
			case tcell.KeyEnter:
				if event.Modifiers()&tcell.ModCtrl != 0 {
					return nil
				}
				setAliasAsLabel()
				return nil
			}
			if handler := list.InputHandler(); handler != nil {
				handler(event, func(p tview.Primitive) {
					if p != nil {
						app.SetFocus(p)
					}
				})
			}
			return nil
		}
		overlayHeight := minInt(36, maxInt(12, len(aliases)+8))
		showStackedModal(box, 68, overlayHeight, list, capture, func() {
			restoreMainState(parentState)
		})
	}
	confirm := func() {
		if len(groups) == 0 {
			statusLine = "Create at least one group."
			refreshStatus()
			return
		}
		for _, group := range groups {
			if len(group.Members) < 2 {
				statusLine = fmt.Sprintf("Group %s must contain at least 2 items.", group.Name)
				refreshStatus()
				return
			}
		}
		result.CustomGroups = make([]FamilyBlastCustomGroup, 0, len(groups))
		for _, group := range groups {
			labels := make([]string, 0, len(group.Members))
			for _, member := range group.Members {
				labels = append(labels, member.LabelName)
			}
			result.CustomGroups = append(result.CustomGroups, FamilyBlastCustomGroup{
				Name:    group.Name,
				Labels:  labels,
				Members: append([]FamilyBlastMember(nil), group.Members...),
			})
		}
		app.Stop()
	}
	removeOrDeleteSelected := func() {
		if activePane != 0 {
			return
		}
		index := groupedList.GetCurrentItem()
		if index < 0 || index >= len(groupedRows) {
			return
		}
		ref := groupedRows[index]
		if !ref.IsGroup && ref.MemberID != "" {
			moveMemberOutOfGroup(ref.Group, ref.MemberID)
			return
		}
		if ref.IsGroup && ref.Group >= 0 {
			deleteGroup(ref.Group)
		}
	}
	addSelectedUngroupedToGroup := func() {
		if activePane != 1 {
			return
		}
		if member, ok := selectedUngroupedMember(); ok {
			showChooseGroupModal(member)
		}
	}
	showSelectedAliases := func() {
		if activePane == 0 {
			index := groupedList.GetCurrentItem()
			if index < 0 || index >= len(groupedRows) {
				return
			}
			ref := groupedRows[index]
			if ref.IsGroup {
				statusLine = "Select an item to view aliases."
				refreshStatus()
				return
			}
		}
		showAliasModal()
	}

	refreshGroupedList = func() {
		groupedList.Clear()
		groupedRows = groupedRows[:0]
		currentIndex := -1
		for gi, group := range groups {
			groupedRows = append(groupedRows, groupedListRef{Group: gi, IsGroup: true})
			groupedList.AddItem(fmt.Sprintf("%s (%d)", group.Name, len(group.Members)), "", 0, nil)
			if gi == selectedGroup && selectedGroupedMemberID == "" {
				currentIndex = len(groupedRows) - 1
			}
			for mi, member := range group.Members {
				memberID := familyBlastMemberKey(member)
				groupedRows = append(groupedRows, groupedListRef{Group: gi, Member: mi, MemberID: memberID})
				groupedList.AddItem("  - "+familyBlastMemberInlineDisplay(member), "", 0, nil)
				if gi == selectedGroup && selectedGroupedMemberID == memberID {
					currentIndex = len(groupedRows) - 1
				}
			}
		}
		if currentIndex < 0 && len(groupedRows) > 0 {
			groupIndex := selectedGroupIndex()
			for i, row := range groupedRows {
				if row.Group == groupIndex && row.IsGroup {
					currentIndex = i
					break
				}
			}
		}
		if currentIndex < 0 && len(groupedRows) > 0 {
			currentIndex = 0
		}
		if currentIndex >= 0 {
			groupedList.SetCurrentItem(currentIndex)
			applyGroupedSelection(currentIndex)
		} else {
			selectedGroupedMemberID = ""
		}
	}
	refreshRightList = func() {
		rightList.Clear()
		for _, member := range ungrouped {
			rightList.AddItem(familyBlastMemberInlineDisplay(member), "", 0, nil)
		}
		if len(ungrouped) > 0 {
			if selectedUngrouped >= len(ungrouped) {
				selectedUngrouped = len(ungrouped) - 1
			}
			rightList.SetCurrentItem(selectedUngrouped)
		} else {
			selectedUngrouped = 0
		}
	}
	refreshStatus = func() {
		statusView.SetText(strings.TrimSpace(statusLine))
	}

	groupedList.SetChangedFunc(func(index int, mainText string, secondaryText string, shortcut rune) {
		applyGroupedSelection(index)
	})
	rightList.SetChangedFunc(func(index int, mainText string, secondaryText string, shortcut rune) {
		selectedUngrouped = index
	})
	groupedList.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil && action == tview.MouseLeftClick {
			setPaneFocus(0)
		}
		return action, event
	})
	rightList.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil && action == tview.MouseLeftClick {
			setPaneFocus(1)
		}
		return action, event
	})

	body := newButtonFlex()
	body.SetBorder(true)
	body.SetTitle(" " + trimColon(page.Title) + " ")
	body.SetTitleAlign(tview.AlignCenter)
	if strings.TrimSpace(page.Message) != "" {
		body.AddItem(textBlock(page.Message), 4, 0, false)
	}

	workArea := tview.NewFlex().
		AddItem(groupedList, 0, 1, false).
		AddItem(rightList, 0, 1, false)
	content := &focusProxyPrimitive{
		Box:   tview.NewBox(),
		child: workArea,
		focusTarget: func() tview.Primitive {
			if activePane == 1 {
				return rightList
			}
			return groupedList
		},
	}
	body.AddItem(content, 0, 1, true)

	body.AddItem(statusView, 1, 0, false)

	actionButtons := buttonRow(
		buttonSpec{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { result.Nav = NavBack; app.Stop() }, Visible: page.AllowBack},
		buttonSpec{Label: "New group", Shortcut: ShortcutNewGroup, Action: createGroup, Visible: true},
		buttonSpec{Label: "Rename", Shortcut: "F2", Action: renameSelected, Visible: true},
		buttonSpec{Label: "Aliases", Shortcut: "Ctrl+L", Action: showSelectedAliases, Visible: true},
		buttonSpec{Label: "Remove / delete", Shortcut: "Del", Action: removeOrDeleteSelected, Visible: true},
		buttonSpec{Label: "Add to group", Shortcut: "Enter", Action: addSelectedUngroupedToGroup, Visible: true},
		buttonSpec{Label: conciseActionLabel(firstNonEmptyText(page.ConfirmText, ButtonApply), ButtonApply), Shortcut: "Ctrl+R", Action: confirm, Visible: true, Primary: true},
	)
	addButtonRow(body, actionButtons)
	addHints(body, []string{"Tab panes | Up/Down select | Enter move item | F2 rename | Ctrl+L aliases | Ctrl+Y copy | Del delete | F4 new group | Ctrl+R apply"})

	mainRoot = infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), body, 148, 36)
	refreshGroupedList()
	refreshRightList()
	refreshStatus()
	setPageRoot(app, mainRoot)
	setPaneFocus(0)
	modal.root = mainRoot
	modal.groupedList = groupedList
	modal.rightList = rightList

	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if len(modalStack) > 0 {
			if capture := modalStack[len(modalStack)-1].capture; capture != nil {
				return capture(event)
			}
			return nil
		}
		if event.Key() != tcell.KeyEnter && handleButtonShortcut(actionButtons, event) {
			return nil
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				result.Nav = NavBack
				app.Stop()
				return nil
			}
		case tcell.KeyTab:
			setPaneFocus((activePane + 1) % 2)
			return nil
		case tcell.KeyBacktab:
			setPaneFocus((activePane + 1) % 2)
			return nil
		case tcell.KeyUp:
			moveListSelection(activeList(), -1)
			return nil
		case tcell.KeyDown:
			moveListSelection(activeList(), 1)
			return nil
		case tcell.KeyHome:
			setListSelection(activeList(), 0)
			return nil
		case tcell.KeyEnd:
			if list := activeList(); list != nil {
				setListSelection(list, list.GetItemCount()-1)
			}
			return nil
		case tcell.KeyPgUp:
			moveListSelection(activeList(), -8)
			return nil
		case tcell.KeyPgDn:
			moveListSelection(activeList(), 8)
			return nil
		case tcell.KeyDelete, tcell.KeyDEL:
			removeOrDeleteSelected()
			return nil
		case tcell.KeyF2:
			renameSelected()
			return nil
		case tcell.KeyEnter:
			if event.Modifiers()&tcell.ModCtrl != 0 {
				confirm()
				return nil
			}
			if activePane == 0 {
				index := groupedList.GetCurrentItem()
				if index < 0 || index >= len(groupedRows) {
					return event
				}
				ref := groupedRows[index]
				if !ref.IsGroup && ref.MemberID != "" {
					moveMemberOutOfGroup(ref.Group, ref.MemberID)
					return nil
				}
				return nil
			}
			if activePane == 1 {
				addSelectedUngroupedToGroup()
				return nil
			}
		}
		if shortcutMatchesEvent(ShortcutNewGroup, event) {
			createGroup()
			return nil
		}
		if shortcutMatchesEvent("Ctrl+L", event) {
			showSelectedAliases()
			return nil
		}
		return event
	})
	return modal
}

func RunFamilyBlastCustomizeModal(page FamilyBlastCustomizePage) (FamilyBlastResult, error) {
	app := newApp()
	var result FamilyBlastResult
	buildFamilyBlastCustomizeModal(page, app, &result)
	if err := runApp(app); err != nil {
		return FamilyBlastResult{}, err
	}
	return result, nil
}

func splitSidebarLines(value string) []string {
	lines := make([]string, 0, 4)
	for _, line := range strings.Split(strings.TrimSpace(value), "\n") {
		for _, part := range strings.Split(line, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				lines = append(lines, part)
			}
		}
	}
	return lines
}

func RunBlastFilterModal(page BlastFilterPage) (BlastFilterResult, error) {
	app := newApp()
	var result BlastFilterResult
	settings := normalizeTUIBlastFilterSettings(page.Settings)
	var mainRoot tview.Primitive

	newInput := func(label string, text string, width int) *tview.InputField {
		input := tview.NewInputField().SetLabel(label + " ").SetText(text).SetFieldWidth(width)
		input.SetFieldTextColor(tview.Styles.PrimaryTextColor)
		input.SetLabelColor(tview.Styles.PrimaryTextColor)
		input.SetFieldBackgroundColor(colorPanel)
		return input
	}

	minIdentity := newInput("minimum identity (%)", settings.MinIdentityPercent, 6)
	minQueryCoverage := newInput("minimum query coverage (%)", settings.MinAlignQueryCoveragePercent, 6)
	maxEValue := newInput("maximum E-value", settings.MaxEValue, 10)
	minLengthRatio := newInput("min target/UniProt length (%)", settings.MinTargetCanonicalLengthPercent, 6)
	maxLengthRatio := newInput("max target/UniProt length (%)", settings.MaxTargetCanonicalLengthPercent, 6)
	minTargetQueryRatio := newInput("min target/query length (%)", settings.MinTargetQueryLengthPercent, 6)
	maxTargetQueryRatio := newInput("max target/query length (%)", settings.MaxTargetQueryLengthPercent, 6)
	minInterProCoverage := newInput("minimum InterPro coverage (%)", settings.MinInterProCoveragePercent, 6)
	strongFallbackMinIdentity := newInput("fallback minimum identity (%)", settings.StrongBlastFallbackMinIdentityPercent, 6)
	strongFallbackMaxEValue := newInput("fallback maximum E-value", settings.StrongBlastFallbackMaxEValue, 10)
	strongFallbackMinTargetQuery := newInput("fallback min target/query (%)", settings.StrongBlastFallbackMinTargetQueryPercent, 6)
	strongFallbackMaxTargetQuery := newInput("fallback max target/query (%)", settings.StrongBlastFallbackMaxTargetQueryPercent, 6)
	strongFallbackMinConsensusSupport := newInput("fallback family members >=", settings.StrongFallbackMinFamilyConsensusSupport, 6)
	strongFallbackMinConsensusPercent := newInput("fallback family support (%)", settings.StrongFallbackMinFamilyConsensusPercent, 6)
	familySemanticMinMatches := newInput("minimum token matches", settings.FamilySemanticMinTokenMatches, 6)
	familySemanticMinPercent := newInput("minimum agreement (%)", settings.FamilySemanticMinAgreementPercent, 6)
	topHitsPerQuery := newInput("rows to keep per query", settings.TopHitsPerQuery, 6)
	minSoftScore := newInput("minimum soft score", settings.MinSoftScore, 6)
	identityWeight := newInput("identity score weight", settings.IdentityWeight, 5)
	coverageWeight := newInput("query coverage score weight", settings.CoverageWeight, 5)
	lengthWeight := newInput("UniProt length score weight", settings.LengthRatioWeight, 5)
	targetQueryLengthWeight := newInput("target/query length score weight", settings.TargetQueryLengthWeight, 5)
	interProWeight := newInput("InterPro present score", settings.InterProWeight, 5)
	interProPartialWeight := newInput("InterPro partial score", settings.InterProPartialWeight, 5)
	interProCoverageWeight := newInput("InterPro coverage score", settings.InterProCoverageWeight, 5)
	reviewedWeight := newInput("reviewed UniProt score", settings.UniProtReviewedWeight, 5)
	annotationWeight := newInput("annotation richness score", settings.UniProtAnnotationWeight, 5)
	familySemanticWeight := newInput("semantic agreement score", settings.FamilySemanticAgreementWeight, 5)
	sequenceCautionPenalty := newInput("sequence caution penalty", settings.PenaltySequenceCaution, 5)
	fragmentPenalty := newInput("fragment record penalty", settings.PenaltyFragment, 5)
	presentReferenceScore := newInput("InterPro present rank score", settings.InterProPresentReferenceScore, 5)
	partialReferenceScore := newInput("InterPro partial rank score", settings.InterProPartialReferenceScore, 5)
	uncertainReferenceScore := newInput("InterPro uncertain rank score", settings.InterProUncertainReferenceScore, 5)
	missingReferencePenalty := newInput("InterPro missing rank penalty", settings.InterProMissingReferencePenalty, 5)
	interProCoverageReferenceDivisor := newInput("InterPro coverage score divisor", settings.InterProCoverageReferenceDivisor, 5)
	uniProtAccessionReferenceScore := newInput("UniProt accession rank score", settings.UniProtAccessionReferenceScore, 5)
	uniProtReviewedReferenceScore := newInput("reviewed UniProt rank score", settings.UniProtReviewedReferenceScore, 5)
	uniProtAnnotationReferenceScore := newInput("annotation rank score", settings.UniProtAnnotationReferenceScore, 5)
	familySemanticReferenceScore := newInput("semantic rank score", settings.FamilySemanticReferenceScore, 5)
	fragmentReferencePenaltyMultiplier := newInput("fragment rank penalty multiplier", settings.FragmentReferencePenaltyMultiplier, 5)
	cautionReferencePenaltyMultiplier := newInput("caution rank penalty multiplier", settings.SequenceCautionReferencePenaltyMultiplier, 5)
	lengthNearDistance := newInput("near length distance (%)", settings.LengthNearDistancePercent, 5)
	lengthNearScore := newInput("near length rank score", settings.LengthNearReferenceScore, 5)
	lengthAcceptableDistance := newInput("acceptable length distance (%)", settings.LengthAcceptableDistancePercent, 5)
	lengthAcceptableScore := newInput("acceptable length rank score", settings.LengthAcceptableReferenceScore, 5)
	lengthFarDistance := newInput("far length distance (%)", settings.LengthFarDistancePercent, 5)
	lengthFarPenalty := newInput("far length rank penalty", settings.LengthFarReferencePenalty, 5)

	identityBox := newCheckboxModule("Reject rows below the identity cutoff", func() bool {
		return strings.TrimSpace(minIdentity.GetText()) != "" && strings.TrimSpace(minIdentity.GetText()) != "0"
	}, func() {
		if strings.TrimSpace(minIdentity.GetText()) == "" || strings.TrimSpace(minIdentity.GetText()) == "0" {
			minIdentity.SetText("30")
		} else {
			minIdentity.SetText("0")
		}
	})
	identityBox.SetBorder(false)
	coverageBox := newCheckboxModule("Reject rows below the query-coverage cutoff", func() bool {
		return strings.TrimSpace(minQueryCoverage.GetText()) != "" && strings.TrimSpace(minQueryCoverage.GetText()) != "0"
	}, func() {
		if strings.TrimSpace(minQueryCoverage.GetText()) == "" || strings.TrimSpace(minQueryCoverage.GetText()) == "0" {
			minQueryCoverage.SetText("50")
		} else {
			minQueryCoverage.SetText("0")
		}
	})
	coverageBox.SetBorder(false)
	eValueBox := newCheckboxModule("Reject rows above the E-value cutoff", func() bool {
		return strings.TrimSpace(maxEValue.GetText()) != "" && strings.TrimSpace(maxEValue.GetText()) != "0"
	}, func() {
		if strings.TrimSpace(maxEValue.GetText()) == "" || strings.TrimSpace(maxEValue.GetText()) == "0" {
			maxEValue.SetText("1e-30")
		} else {
			maxEValue.SetText("0")
		}
	})
	eValueBox.SetBorder(false)
	lengthBox := newCheckboxModule("Check target length against UniProt canonical length", func() bool {
		return settings.UseTargetCanonicalLengthRatio
	}, func() {
		settings.UseTargetCanonicalLengthRatio = !settings.UseTargetCanonicalLengthRatio
	})
	targetQueryLengthBox := newCheckboxModule("Check target length against query length", func() bool {
		return settings.UseTargetQueryLengthRatio
	}, func() {
		settings.UseTargetQueryLengthRatio = !settings.UseTargetQueryLengthRatio
	})
	requireLengthRatio := newCheckboxModule("Require canonical-length data", func() bool { return settings.RequireTargetCanonicalLengthRatio }, func() { settings.RequireTargetCanonicalLengthRatio = !settings.RequireTargetCanonicalLengthRatio })
	requireTargetQueryRatio := newCheckboxModule("Reject rows missing target/query length data", func() bool { return settings.RequireTargetQueryLengthRatio }, func() { settings.RequireTargetQueryLengthRatio = !settings.RequireTargetQueryLengthRatio })
	requireUniProt := newCheckboxModule("Reject rows without a UniProt accession", func() bool { return settings.RequireUniProtAccession }, func() { settings.RequireUniProtAccession = !settings.RequireUniProtAccession })
	preferReviewed := newCheckboxModule("Prefer reviewed UniProt records", func() bool { return settings.PreferUniProtReviewed }, func() { settings.PreferUniProtReviewed = !settings.PreferUniProtReviewed })
	rejectFragments := newCheckboxModule("Reject UniProt fragment records", func() bool { return settings.RejectUniProtFragments }, func() { settings.RejectUniProtFragments = !settings.RejectUniProtFragments })
	rejectCautions := newCheckboxModule("Reject UniProt sequence cautions", func() bool { return settings.RejectUniProtSequenceCautions }, func() { settings.RejectUniProtSequenceCautions = !settings.RejectUniProtSequenceCautions })
	strongFallback := newCheckboxModule("Let very strong BLAST evidence rescue weak references", func() bool { return settings.AllowStrongBlastFallbackWithoutReferences }, func() {
		settings.AllowStrongBlastFallbackWithoutReferences = !settings.AllowStrongBlastFallbackWithoutReferences
	})
	requireFallbackConsensus := newCheckboxModule("Require family-member support for fallback rescue", func() bool { return settings.RequireFamilyConsensusForStrongFallback }, func() {
		settings.RequireFamilyConsensusForStrongFallback = !settings.RequireFamilyConsensusForStrongFallback
	})
	useFamilySemantic := newCheckboxModule("Compare query family name with annotations", func() bool { return settings.UseFamilySemanticAgreement }, func() {
		settings.UseFamilySemanticAgreement = !settings.UseFamilySemanticAgreement
	})
	requireFamilySemantic := newCheckboxModule("Reject rows with poor family-name agreement", func() bool { return settings.RequireFamilySemanticAgreement }, func() {
		settings.RequireFamilySemanticAgreement = !settings.RequireFamilySemanticAgreement
	})
	familySemanticBypass := newCheckboxModule("Let strong reference evidence override name mismatch", func() bool { return settings.FamilySemanticAllowStrongReferenceBypass }, func() {
		settings.FamilySemanticAllowStrongReferenceBypass = !settings.FamilySemanticAllowStrongReferenceBypass
	})
	keepBestIsoform := newCheckboxModule("Keep only the best isoform per target gene", func() bool { return settings.KeepBestIsoformPerTargetGene }, func() { settings.KeepBestIsoformPerTargetGene = !settings.KeepBestIsoformPerTargetGene })
	keepTopHits := newCheckboxModule("Keep only the top-ranked rows per query", func() bool { return settings.KeepTopHitsPerQuery }, func() { settings.KeepTopHitsPerQuery = !settings.KeepTopHitsPerQuery })
	rankingOrder := newInput("order", settings.RankingTieBreakerOrder, 24)
	preferEValue := newCheckboxModule("Tie break: lower E-value wins", func() bool { return settings.PreferLowerEValueWhenTies }, func() { settings.PreferLowerEValueWhenTies = !settings.PreferLowerEValueWhenTies })
	preferIdentity := newCheckboxModule("Tie break: higher identity wins", func() bool { return settings.PreferHigherIdentityWhenTies }, func() { settings.PreferHigherIdentityWhenTies = !settings.PreferHigherIdentityWhenTies })
	preferCoverage := newCheckboxModule("Tie break: higher query coverage wins", func() bool { return settings.PreferHigherCoverageWhenTies }, func() { settings.PreferHigherCoverageWhenTies = !settings.PreferHigherCoverageWhenTies })
	preferReference := newCheckboxModule("Tie break: stronger reference evidence wins", func() bool { return settings.PreferHigherReferenceScoreWhenTies }, func() { settings.PreferHigherReferenceScoreWhenTies = !settings.PreferHigherReferenceScoreWhenTies })
	preferFilterScore := newCheckboxModule("Ranking: use the soft filter score first", func() bool { return settings.PreferHigherFilterScoreWhenRanking }, func() { settings.PreferHigherFilterScoreWhenRanking = !settings.PreferHigherFilterScoreWhenRanking })
	preferBitscore := newCheckboxModule("Tie break: higher BLAST bitscore wins", func() bool { return settings.PreferHigherBitscoreWhenTies }, func() { settings.PreferHigherBitscoreWhenTies = !settings.PreferHigherBitscoreWhenTies })
	hardFail := newCheckboxModule("Reject when any enabled hard rule fails", func() bool { return settings.RejectIfAnyHardRuleFails }, func() { settings.RejectIfAnyHardRuleFails = !settings.RejectIfAnyHardRuleFails })
	enableSoftScore := newCheckboxModule("Enable soft evidence score", func() bool { return settings.EnableSoftScore }, func() { settings.EnableSoftScore = !settings.EnableSoftScore })

	for _, box := range []*checkboxModule{identityBox, coverageBox, eValueBox, lengthBox, targetQueryLengthBox, requireLengthRatio, requireTargetQueryRatio, requireUniProt, preferReviewed, rejectFragments, rejectCautions, strongFallback, requireFallbackConsensus, useFamilySemantic, requireFamilySemantic, familySemanticBypass, keepBestIsoform, keepTopHits, preferEValue, preferIdentity, preferCoverage, preferReference, preferFilterScore, preferBitscore, hardFail, enableSoftScore} {
		box.SetBorder(false)
	}

	module := newButtonFlex()
	module.SetBorder(true)
	module.SetTitle(" BLAST filter parameters ")
	module.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(module.Box, true)
	attachFocusBorder(module.Box)
	if strings.TrimSpace(page.Message) != "" {
		module.AddItem(textBlock(page.Message), 3, 0, false)
	}
	filterControlHeight := func(primitive tview.Primitive) int {
		if box, ok := primitive.(*checkboxModule); ok {
			if len([]rune(strings.TrimSpace(box.label))) > 34 {
				return 2
			}
		}
		return 1
	}
	thresholdModule := newButtonFlex()
	thresholdModule.SetBorder(true)
	thresholdModule.SetTitle(" Alignment and length rules ")
	thresholdModule.SetTitleAlign(tview.AlignCenter)
	thresholdModule.AddItem(textBlock("Use this page for hard pass/fail rules based on BLAST strength and protein length. Identity, query coverage, and E-value stay off by default; length checks are the conservative default guards."), 4, 0, false)
	thresholdModule.AddItem(sectionHeader("Optional BLAST-strength cutoffs"), 1, 0, false)
	for _, primitive := range []tview.Primitive{identityBox, minIdentity, coverageBox, minQueryCoverage, eValueBox, maxEValue} {
		thresholdModule.AddItem(primitive, filterControlHeight(primitive), 0, primitive == minIdentity)
	}
	thresholdModule.AddItem(sectionHeader("Target length compared with query"), 1, 0, false)
	thresholdModule.AddItem(targetQueryLengthBox, 1, 0, false)
	thresholdModule.AddItem(requireTargetQueryRatio, 1, 0, false)
	thresholdModule.AddItem(minTargetQueryRatio, 1, 0, true)
	thresholdModule.AddItem(maxTargetQueryRatio, 1, 0, true)
	thresholdModule.AddItem(sectionHeader("Target length compared with UniProt"), 1, 0, false)
	thresholdModule.AddItem(lengthBox, 1, 0, false)
	thresholdModule.AddItem(requireLengthRatio, 1, 0, false)
	thresholdModule.AddItem(minLengthRatio, 1, 0, true)
	thresholdModule.AddItem(maxLengthRatio, 1, 0, true)

	semanticModule := newButtonFlex()
	semanticModule.SetBorder(true)
	semanticModule.SetTitle(" Family-name agreement ")
	semanticModule.SetTitleAlign(tview.AlignCenter)
	semanticModule.AddItem(textBlock("Compare the query/family name with UniProt and InterPro annotation text. This helps catch plausible-looking hits from a neighboring but different family."), 4, 0, false)
	semanticModule.AddItem(sectionHeader("Name-agreement behavior"), 1, 0, false)
	for _, primitive := range []tview.Primitive{useFamilySemantic, requireFamilySemantic, familySemanticBypass} {
		semanticModule.AddItem(primitive, filterControlHeight(primitive), 0, false)
	}
	semanticModule.AddItem(sectionHeader("Minimum agreement"), 1, 0, false)
	for _, primitive := range []tview.Primitive{familySemanticMinMatches, familySemanticMinPercent} {
		semanticModule.AddItem(primitive, 1, 0, primitive == familySemanticMinMatches)
	}

	referenceModule := newButtonFlex()
	referenceModule.SetBorder(true)
	referenceModule.SetTitle(" External-reference rules ")
	referenceModule.SetTitleAlign(tview.AlignCenter)
	referenceModule.AddItem(sectionHeader("UniProt evidence"), 1, 0, false)
	for _, primitive := range []tview.Primitive{requireUniProt, preferReviewed, rejectFragments, rejectCautions} {
		referenceModule.AddItem(primitive, filterControlHeight(primitive), 0, false)
	}
	referenceModule.AddItem(textBlock("InterPro conserved-region status is retired from the active filter UI and runtime. The seven active InterPro annotation columns remain available in BLAST results when InterPro enrichment is enabled."), 3, 0, false)
	referenceModule.AddItem(sectionHeader("Fallback rescue for very strong BLAST hits"), 1, 0, false)
	for _, primitive := range []tview.Primitive{strongFallback, strongFallbackMinIdentity, strongFallbackMaxEValue, strongFallbackMinTargetQuery, strongFallbackMaxTargetQuery, requireFallbackConsensus, strongFallbackMinConsensusSupport, strongFallbackMinConsensusPercent} {
		referenceModule.AddItem(primitive, filterControlHeight(primitive), 0, false)
	}

	rankingModule := newButtonFlex()
	rankingModule.SetBorder(true)
	rankingModule.SetTitle(" Keep and rank rows ")
	rankingModule.SetTitleAlign(tview.AlignCenter)
	rankingModule.AddItem(textBlock("Control how many rows stay selected, then choose the ranking order used when several hits look similar."), 2, 0, false)
	rankingModule.AddItem(sectionHeader("Rows kept after ranking"), 1, 0, false)
	for _, primitive := range []tview.Primitive{keepBestIsoform, keepTopHits, topHitsPerQuery} {
		rankingModule.AddItem(primitive, filterControlHeight(primitive), 0, primitive == topHitsPerQuery)
	}
	rankingModule.AddItem(sectionHeader("Priority list and tie breaks"), 1, 0, false)
	rankingModule.AddItem(textBlock("Ranking priority list. Edit comma-separated names in order."), 2, 0, false)
	for _, primitive := range []tview.Primitive{rankingOrder, preferFilterScore, preferEValue, preferIdentity, preferCoverage, preferReference, preferBitscore} {
		rankingModule.AddItem(primitive, filterControlHeight(primitive), 0, primitive == rankingOrder)
	}
	rankingModule.AddItem(sectionHeader("Final pass/fail score"), 1, 0, false)
	for _, primitive := range []tview.Primitive{hardFail, enableSoftScore, minSoftScore} {
		rankingModule.AddItem(primitive, filterControlHeight(primitive), 0, primitive == minSoftScore)
	}

	softScoreModule := newButtonFlex()
	softScoreModule.SetBorder(true)
	softScoreModule.SetTitle(" Soft evidence score ")
	softScoreModule.SetTitleAlign(tview.AlignCenter)
	referenceScoreModule := newButtonFlex()
	referenceScoreModule.SetBorder(true)
	referenceScoreModule.SetTitle(" Reference ranking score ")
	referenceScoreModule.SetTitleAlign(tview.AlignCenter)
	softScoreModule.AddItem(textBlock("Weights used by the optional soft score. Higher values make that evidence count more; penalties subtract from weak or risky rows."), 3, 0, false)
	softScoreModule.AddItem(sectionHeader("BLAST and length evidence"), 1, 0, false)
	for _, primitive := range []tview.Primitive{identityWeight, coverageWeight, lengthWeight, targetQueryLengthWeight} {
		softScoreModule.AddItem(primitive, 1, 0, false)
	}
	softScoreModule.AddItem(sectionHeader("Reference and name evidence"), 1, 0, false)
	for _, primitive := range []tview.Primitive{interProWeight, interProPartialWeight, interProCoverageWeight, reviewedWeight, annotationWeight, familySemanticWeight} {
		softScoreModule.AddItem(primitive, 1, 0, false)
	}
	softScoreModule.AddItem(sectionHeader("Penalties"), 1, 0, false)
	for _, primitive := range []tview.Primitive{sequenceCautionPenalty, fragmentPenalty} {
		softScoreModule.AddItem(primitive, 1, 0, false)
	}
	referenceScoreModule.AddItem(textBlock("Scores used to rank external-reference evidence before the best rows are kept."), 2, 0, false)
	referenceScoreModule.AddItem(sectionHeader("InterPro evidence"), 1, 0, false)
	for _, primitive := range []tview.Primitive{presentReferenceScore, partialReferenceScore, uncertainReferenceScore, missingReferencePenalty, interProCoverageReferenceDivisor} {
		referenceScoreModule.AddItem(primitive, 1, 0, false)
	}
	referenceScoreModule.AddItem(sectionHeader("UniProt and family-name evidence"), 1, 0, false)
	for _, primitive := range []tview.Primitive{uniProtAccessionReferenceScore, uniProtReviewedReferenceScore, uniProtAnnotationReferenceScore, familySemanticReferenceScore} {
		referenceScoreModule.AddItem(primitive, 1, 0, false)
	}
	referenceScoreModule.AddItem(sectionHeader("Fragment and caution penalties"), 1, 0, false)
	for _, primitive := range []tview.Primitive{fragmentReferencePenaltyMultiplier, cautionReferencePenaltyMultiplier} {
		referenceScoreModule.AddItem(primitive, 1, 0, false)
	}
	referenceScoreModule.AddItem(sectionHeader("Length-distance bands"), 1, 0, false)
	for _, primitive := range []tview.Primitive{lengthNearDistance, lengthNearScore, lengthAcceptableDistance, lengthAcceptableScore, lengthFarDistance, lengthFarPenalty} {
		referenceScoreModule.AddItem(primitive, 1, 0, false)
	}

	modules := []struct {
		page     int
		box      *buttonFlex
		controls []tview.Primitive
	}{
		{page: 0, box: thresholdModule, controls: []tview.Primitive{identityBox, minIdentity, coverageBox, minQueryCoverage, eValueBox, maxEValue, targetQueryLengthBox, requireTargetQueryRatio, minTargetQueryRatio, maxTargetQueryRatio, lengthBox, requireLengthRatio, minLengthRatio, maxLengthRatio}},
		{page: 0, box: referenceModule, controls: []tview.Primitive{requireUniProt, preferReviewed, rejectFragments, rejectCautions, strongFallback, requireFallbackConsensus, strongFallbackMinIdentity, strongFallbackMaxEValue, strongFallbackMinTargetQuery, strongFallbackMaxTargetQuery, strongFallbackMinConsensusSupport, strongFallbackMinConsensusPercent}},
		{page: 0, box: semanticModule, controls: []tview.Primitive{useFamilySemantic, requireFamilySemantic, familySemanticBypass, familySemanticMinMatches, familySemanticMinPercent}},
		{page: 1, box: rankingModule, controls: []tview.Primitive{keepBestIsoform, keepTopHits, topHitsPerQuery, rankingOrder, preferFilterScore, preferEValue, preferIdentity, preferCoverage, preferReference, preferBitscore, hardFail, enableSoftScore, minSoftScore}},
		{page: 1, box: softScoreModule, controls: []tview.Primitive{identityWeight, coverageWeight, lengthWeight, targetQueryLengthWeight, interProWeight, interProPartialWeight, interProCoverageWeight, reviewedWeight, annotationWeight, familySemanticWeight, sequenceCautionPenalty, fragmentPenalty}},
		{page: 1, box: referenceScoreModule, controls: []tview.Primitive{presentReferenceScore, partialReferenceScore, uncertainReferenceScore, missingReferencePenalty, interProCoverageReferenceDivisor, uniProtAccessionReferenceScore, uniProtReviewedReferenceScore, uniProtAnnotationReferenceScore, familySemanticReferenceScore, fragmentReferencePenaltyMultiplier, cautionReferencePenaltyMultiplier, lengthNearDistance, lengthNearScore, lengthAcceptableDistance, lengthAcceptableScore, lengthFarDistance, lengthFarPenalty}},
	}
	pageSelector := &pageSelectorPrimitive{Box: tview.NewBox(), totalPages: 2, currentPage: 0}

	pageOne := tview.NewFlex().SetDirection(tview.FlexColumn)
	pageOne.AddItem(thresholdModule, 0, 1, true)
	pageOne.AddItem(referenceModule, 0, 1, false)
	pageOne.AddItem(semanticModule, 0, 1, false)

	pageTwo := tview.NewFlex().SetDirection(tview.FlexColumn)
	pageTwo.AddItem(rankingModule, 0, 1, true)
	pageTwo.AddItem(softScoreModule, 0, 1, false)
	pageTwo.AddItem(referenceScoreModule, 0, 1, false)

	pageContainer := tview.NewPages()
	pageContainer.AddPage("page-0", pageOne, true, true)
	pageContainer.AddPage("page-1", pageTwo, true, false)
	module.AddItem(pageSelector, 3, 0, false)
	module.AddItem(pageContainer, 0, 1, true)

	moduleIndex := 0
	controlIndexes := make([]int, len(modules))
	controlIndexes[0] = 1
	activePage := 0
	setActivePage := func(pageIndex int) {
		if pageIndex < 0 {
			pageIndex = 1
		}
		if pageIndex > 1 {
			pageIndex = 0
		}
		activePage = pageIndex
		pageContainer.SwitchToPage(fmt.Sprintf("page-%d", pageIndex))
		pageSelector.currentPage = pageIndex
		if pageIndex == 0 {
			pageSelector.summary = "Settings page 1/2 | Rules and evidence"
		} else {
			pageSelector.summary = "Settings page 2/2 | Ranking and scores"
		}
	}
	currentControls := func() []tview.Primitive {
		if moduleIndex < 0 || moduleIndex >= len(modules) {
			return nil
		}
		return modules[moduleIndex].controls
	}
	setModuleFocus := func(index int) {
		if index < 0 {
			index = len(modules) - 1
		}
		if index >= len(modules) {
			index = 0
		}
		moduleIndex = index
		controls := currentControls()
		if len(controls) == 0 {
			return
		}
		if controlIndexes[moduleIndex] < 0 {
			controlIndexes[moduleIndex] = len(controls) - 1
		}
		if controlIndexes[moduleIndex] >= len(controls) {
			controlIndexes[moduleIndex] = 0
		}
		setActivePage(modules[moduleIndex].page)
		for i := range modules {
			setFocusBorder(modules[i].box.Box, i == moduleIndex)
			for _, primitive := range modules[i].controls {
				if box := primitiveBox(primitive); box != nil {
					setFocusBorder(box, false)
				}
			}
		}
		if box := primitiveBox(controls[controlIndexes[moduleIndex]]); box != nil {
			setFocusBorder(box, true)
		}
		app.SetFocus(controls[controlIndexes[moduleIndex]])
	}
	setControlFocus := func(index int) {
		controls := currentControls()
		if len(controls) == 0 {
			return
		}
		if index < 0 {
			index = len(controls) - 1
		}
		if index >= len(controls) {
			index = 0
		}
		controlIndexes[moduleIndex] = index
		setModuleFocus(moduleIndex)
	}
	pageSelector.onSelect = func(pageIndex int) {
		for i := range modules {
			if modules[i].page == pageIndex {
				setModuleFocus(i)
				return
			}
		}
		setActivePage(pageIndex)
	}
	focusedInput := func() *tview.InputField {
		controls := currentControls()
		if len(controls) == 0 {
			return nil
		}
		input, _ := controls[controlIndexes[moduleIndex]].(*tview.InputField)
		return input
	}
	toggleFocused := func() bool {
		controls := currentControls()
		if len(controls) == 0 {
			return false
		}
		if box, ok := controls[controlIndexes[moduleIndex]].(*checkboxModule); ok {
			box.toggleChecked()
			return true
		}
		return false
	}
	closeWithNav := func(nav NavAction) {
		result.Nav = nav
		app.Stop()
	}
	confirm := func() {
		result.Settings = BlastFilterSettings{
			MinIdentityPercent:                        minIdentity.GetText(),
			MinAlignQueryCoveragePercent:              minQueryCoverage.GetText(),
			MaxEValue:                                 maxEValue.GetText(),
			UseTargetCanonicalLengthRatio:             settings.UseTargetCanonicalLengthRatio,
			RequireTargetCanonicalLengthRatio:         settings.RequireTargetCanonicalLengthRatio,
			MinTargetCanonicalLengthPercent:           minLengthRatio.GetText(),
			MaxTargetCanonicalLengthPercent:           maxLengthRatio.GetText(),
			UseTargetQueryLengthRatio:                 settings.UseTargetQueryLengthRatio,
			RequireTargetQueryLengthRatio:             settings.RequireTargetQueryLengthRatio,
			MinTargetQueryLengthPercent:               minTargetQueryRatio.GetText(),
			MaxTargetQueryLengthPercent:               maxTargetQueryRatio.GetText(),
			RequireUniProtAccession:                   settings.RequireUniProtAccession,
			PreferUniProtReviewed:                     settings.PreferUniProtReviewed,
			RejectUniProtFragments:                    settings.RejectUniProtFragments,
			RejectUniProtSequenceCautions:             settings.RejectUniProtSequenceCautions,
			InterProDomainMode:                        settings.InterProDomainMode,
			RequireInterProConservedRegion:            settings.RequireInterProConservedRegion,
			AllowInterProPartial:                      settings.AllowInterProPartial,
			RejectInterProMissing:                     settings.RejectInterProMissing,
			RejectInterProUncertain:                   settings.RejectInterProUncertain,
			RequireInterProCoverageWhenUsed:           settings.RequireInterProCoverageWhenUsed,
			MinInterProCoveragePercent:                minInterProCoverage.GetText(),
			AllowStrongBlastFallbackWithoutReferences: settings.AllowStrongBlastFallbackWithoutReferences,
			StrongBlastFallbackMinIdentityPercent:     strongFallbackMinIdentity.GetText(),
			StrongBlastFallbackMaxEValue:              strongFallbackMaxEValue.GetText(),
			StrongBlastFallbackMinTargetQueryPercent:  strongFallbackMinTargetQuery.GetText(),
			StrongBlastFallbackMaxTargetQueryPercent:  strongFallbackMaxTargetQuery.GetText(),
			RequireFamilyConsensusForStrongFallback:   settings.RequireFamilyConsensusForStrongFallback,
			StrongFallbackMinFamilyConsensusSupport:   strongFallbackMinConsensusSupport.GetText(),
			StrongFallbackMinFamilyConsensusPercent:   strongFallbackMinConsensusPercent.GetText(),
			UseFamilySemanticAgreement:                settings.UseFamilySemanticAgreement,
			RequireFamilySemanticAgreement:            settings.RequireFamilySemanticAgreement,
			FamilySemanticMinTokenMatches:             familySemanticMinMatches.GetText(),
			FamilySemanticMinAgreementPercent:         familySemanticMinPercent.GetText(),
			FamilySemanticAllowStrongReferenceBypass:  settings.FamilySemanticAllowStrongReferenceBypass,
			KeepBestIsoformPerTargetGene:              settings.KeepBestIsoformPerTargetGene,
			KeepTopHitsPerQuery:                       settings.KeepTopHitsPerQuery,
			TopHitsPerQuery:                           topHitsPerQuery.GetText(),
			RankingTieBreakerOrder:                    rankingOrder.GetText(),
			PreferHigherFilterScoreWhenRanking:        settings.PreferHigherFilterScoreWhenRanking,
			PreferLowerEValueWhenTies:                 settings.PreferLowerEValueWhenTies,
			PreferHigherIdentityWhenTies:              settings.PreferHigherIdentityWhenTies,
			PreferHigherCoverageWhenTies:              settings.PreferHigherCoverageWhenTies,
			PreferHigherReferenceScoreWhenTies:        settings.PreferHigherReferenceScoreWhenTies,
			PreferHigherBitscoreWhenTies:              settings.PreferHigherBitscoreWhenTies,
			RejectIfAnyHardRuleFails:                  settings.RejectIfAnyHardRuleFails,
			EnableSoftScore:                           settings.EnableSoftScore,
			MinSoftScore:                              minSoftScore.GetText(),
			IdentityWeight:                            identityWeight.GetText(),
			CoverageWeight:                            coverageWeight.GetText(),
			LengthRatioWeight:                         lengthWeight.GetText(),
			TargetQueryLengthWeight:                   targetQueryLengthWeight.GetText(),
			InterProWeight:                            interProWeight.GetText(),
			InterProPartialWeight:                     interProPartialWeight.GetText(),
			InterProCoverageWeight:                    interProCoverageWeight.GetText(),
			UniProtReviewedWeight:                     reviewedWeight.GetText(),
			UniProtAnnotationWeight:                   annotationWeight.GetText(),
			FamilySemanticAgreementWeight:             familySemanticWeight.GetText(),
			PenaltySequenceCaution:                    sequenceCautionPenalty.GetText(),
			PenaltyFragment:                           fragmentPenalty.GetText(),
			InterProPresentReferenceScore:             presentReferenceScore.GetText(),
			InterProPartialReferenceScore:             partialReferenceScore.GetText(),
			InterProUncertainReferenceScore:           uncertainReferenceScore.GetText(),
			InterProMissingReferencePenalty:           missingReferencePenalty.GetText(),
			InterProCoverageReferenceDivisor:          interProCoverageReferenceDivisor.GetText(),
			UniProtAccessionReferenceScore:            uniProtAccessionReferenceScore.GetText(),
			UniProtReviewedReferenceScore:             uniProtReviewedReferenceScore.GetText(),
			UniProtAnnotationReferenceScore:           uniProtAnnotationReferenceScore.GetText(),
			FamilySemanticReferenceScore:              familySemanticReferenceScore.GetText(),
			FragmentReferencePenaltyMultiplier:        fragmentReferencePenaltyMultiplier.GetText(),
			SequenceCautionReferencePenaltyMultiplier: cautionReferencePenaltyMultiplier.GetText(),
			LengthNearDistancePercent:                 lengthNearDistance.GetText(),
			LengthNearReferenceScore:                  lengthNearScore.GetText(),
			LengthAcceptableDistancePercent:           lengthAcceptableDistance.GetText(),
			LengthAcceptableReferenceScore:            lengthAcceptableScore.GetText(),
			LengthFarDistancePercent:                  lengthFarDistance.GetText(),
			LengthFarReferencePenalty:                 lengthFarPenalty.GetText(),
		}
		app.Stop()
	}
	clearFilter := func() {
		result.ClearFilter = true
		app.Stop()
	}

	showHelp := func() {
		_ = openOnlineHelp(helpTopicBlastFilter)
	}

	addButtonRow(module, closeOnlyModalButtons([]buttonSpec{
		{Label: ButtonClearFilter, Shortcut: ShortcutClearFilter, Action: clearFilter, Visible: true},
		{Label: ButtonHelp, Shortcut: ShortcutHelp, Action: showHelp, Visible: true},
	}, true, firstNonEmptyText(page.ConfirmText, ButtonFilter), ShortcutConfirm, func() { closeWithNav(NavBack) }, confirm))
	addHints(module, []string{"Tab switches sections. Up/Down moves within the active section. Space toggles a checkbox. Enter advances and applies from the final page. Ctrl+L clears filter marks and reselects all rows. F1 opens help."})

	filterContentRows := 3 + maxInt(31, 46)
	if strings.TrimSpace(page.Message) != "" {
		filterContentRows += 3
	}
	filterContentRows += 2
	mainRoot = infoModalRoot(modalFramePage(page.Breadcrumb, page.Path, page.Title), module, 148, modalHeightForContent(filterContentRows, 50, 58))
	setPageRoot(app, mainRoot)
	setActivePage(activePage)
	setModuleFocus(moduleIndex)
	installInputCapture(app, func(event *tcell.EventKey) *tcell.EventKey {
		if shortcutMatchesEvent(ShortcutHelp, event) {
			showHelp()
			return nil
		}
		if shortcutMatchesEvent(ShortcutClearFilter, event) {
			clearFilter()
			return nil
		}
		if input := focusedInput(); input != nil && inputFieldEditKey(event) {
			deliverInputFieldKey(input, event, app)
			return nil
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if page.AllowBack {
				closeWithNav(NavBack)
				return nil
			}
		case tcell.KeyUp:
			setControlFocus(controlIndexes[moduleIndex] - 1)
			return nil
		case tcell.KeyDown:
			setControlFocus(controlIndexes[moduleIndex] + 1)
			return nil
		case tcell.KeyTab:
			setModuleFocus(moduleIndex + 1)
			return nil
		case tcell.KeyBacktab:
			setModuleFocus(moduleIndex - 1)
			return nil
		case tcell.KeyEnter:
			if moduleIndex >= len(modules)-1 {
				confirm()
			} else {
				setModuleFocus(moduleIndex + 1)
			}
			return nil
		case tcell.KeyRune:
			if event.Rune() == ' ' && toggleFocused() {
				return nil
			}
		}
		return event
	})
	if err := runApp(app); err != nil {
		return BlastFilterResult{}, err
	}
	return result, nil
}

func normalizeTUIInterProSettings(settings InterProConservedRegionSettings) InterProConservedRegionSettings {
	if !settings.CompareWithQuery && settings.PresentMinCoverage == "" && settings.PartialMinCoverage == "" {
		settings.CompareWithQuery = true
	}
	if !settings.UsePfamAccession && !settings.UseInterProAccession && !settings.UseSignatureAccession && !settings.UseEntryType && !settings.UseEntryName && !settings.UseCoverage && !settings.UseMatchRegions {
		settings.UsePfamAccession = true
		settings.UseInterProAccession = true
		settings.UseSignatureAccession = true
		settings.UseEntryType = true
		settings.UseCoverage = true
		settings.UseMatchRegions = true
	}
	if strings.TrimSpace(settings.PresentMinCoverage) == "" {
		settings.PresentMinCoverage = "70"
	}
	if strings.TrimSpace(settings.PartialMinCoverage) == "" {
		settings.PartialMinCoverage = "25"
	}
	if strings.TrimSpace(settings.PresentMinMatchedItems) == "" {
		settings.PresentMinMatchedItems = "1"
	}
	if strings.TrimSpace(settings.PartialMinMatchedItems) == "" {
		settings.PartialMinMatchedItems = "1"
	}
	return settings
}

func normalizeTUIBlastFilterSettings(settings BlastFilterSettings) BlastFilterSettings {
	if strings.TrimSpace(settings.MinIdentityPercent) == "" {
		settings.MinIdentityPercent = "0"
	}
	if strings.TrimSpace(settings.MinAlignQueryCoveragePercent) == "" {
		settings.MinAlignQueryCoveragePercent = "0"
	}
	if strings.TrimSpace(settings.MaxEValue) == "" {
		settings.MaxEValue = "0"
	}
	if !settings.UseTargetCanonicalLengthRatio {
		settings.RequireTargetCanonicalLengthRatio = false
	}
	if strings.TrimSpace(settings.MinTargetCanonicalLengthPercent) == "" {
		settings.MinTargetCanonicalLengthPercent = "70"
	}
	if strings.TrimSpace(settings.MaxTargetCanonicalLengthPercent) == "" {
		settings.MaxTargetCanonicalLengthPercent = "130"
	}
	if !settings.UseTargetQueryLengthRatio {
		settings.RequireTargetQueryLengthRatio = false
	}
	if strings.TrimSpace(settings.MinTargetQueryLengthPercent) == "" {
		settings.MinTargetQueryLengthPercent = "60"
	}
	if strings.TrimSpace(settings.MaxTargetQueryLengthPercent) == "" {
		settings.MaxTargetQueryLengthPercent = "160"
	}
	if strings.TrimSpace(settings.InterProDomainMode) == "" {
		settings.InterProDomainMode = "conserved_region"
	}
	if strings.TrimSpace(settings.MinInterProCoveragePercent) == "" {
		settings.MinInterProCoveragePercent = "0"
	}
	if strings.TrimSpace(settings.StrongBlastFallbackMinIdentityPercent) == "" {
		settings.StrongBlastFallbackMinIdentityPercent = "40"
	}
	if strings.TrimSpace(settings.StrongBlastFallbackMaxEValue) == "" {
		settings.StrongBlastFallbackMaxEValue = "1e-80"
	}
	if strings.TrimSpace(settings.StrongBlastFallbackMinTargetQueryPercent) == "" {
		settings.StrongBlastFallbackMinTargetQueryPercent = "80"
	}
	if strings.TrimSpace(settings.StrongBlastFallbackMaxTargetQueryPercent) == "" {
		settings.StrongBlastFallbackMaxTargetQueryPercent = "120"
	}
	if strings.TrimSpace(settings.StrongFallbackMinFamilyConsensusSupport) == "" {
		settings.StrongFallbackMinFamilyConsensusSupport = "2"
	}
	if strings.TrimSpace(settings.StrongFallbackMinFamilyConsensusPercent) == "" {
		settings.StrongFallbackMinFamilyConsensusPercent = "35"
	}
	if strings.TrimSpace(settings.FamilySemanticMinTokenMatches) == "" {
		settings.FamilySemanticMinTokenMatches = "1"
	}
	if strings.TrimSpace(settings.FamilySemanticMinAgreementPercent) == "" {
		settings.FamilySemanticMinAgreementPercent = "20"
	}
	if strings.TrimSpace(settings.RankingTieBreakerOrder) == "" {
		settings.RankingTieBreakerOrder = "score,identity,coverage,reference,evalue,bitscore"
	}
	if strings.TrimSpace(settings.TopHitsPerQuery) == "" {
		settings.TopHitsPerQuery = "10"
	}
	if strings.TrimSpace(settings.MinSoftScore) == "" {
		settings.MinSoftScore = "5"
	}
	if strings.TrimSpace(settings.IdentityWeight) == "" {
		settings.IdentityWeight = "2"
	}
	if strings.TrimSpace(settings.CoverageWeight) == "" {
		settings.CoverageWeight = "2"
	}
	if strings.TrimSpace(settings.LengthRatioWeight) == "" {
		settings.LengthRatioWeight = "2"
	}
	if strings.TrimSpace(settings.TargetQueryLengthWeight) == "" {
		settings.TargetQueryLengthWeight = "2"
	}
	if strings.TrimSpace(settings.InterProWeight) == "" {
		settings.InterProWeight = "3"
	}
	if strings.TrimSpace(settings.InterProPartialWeight) == "" {
		settings.InterProPartialWeight = "1"
	}
	if strings.TrimSpace(settings.InterProCoverageWeight) == "" {
		settings.InterProCoverageWeight = "1"
	}
	if strings.TrimSpace(settings.UniProtReviewedWeight) == "" {
		settings.UniProtReviewedWeight = "1"
	}
	if strings.TrimSpace(settings.UniProtAnnotationWeight) == "" {
		settings.UniProtAnnotationWeight = "1"
	}
	if strings.TrimSpace(settings.FamilySemanticAgreementWeight) == "" {
		settings.FamilySemanticAgreementWeight = "2"
	}
	if strings.TrimSpace(settings.PenaltySequenceCaution) == "" {
		settings.PenaltySequenceCaution = "2"
	}
	if strings.TrimSpace(settings.PenaltyFragment) == "" {
		settings.PenaltyFragment = "3"
	}
	if strings.TrimSpace(settings.InterProPresentReferenceScore) == "" {
		settings.InterProPresentReferenceScore = "80"
	}
	if strings.TrimSpace(settings.InterProPartialReferenceScore) == "" {
		settings.InterProPartialReferenceScore = "35"
	}
	if strings.TrimSpace(settings.InterProUncertainReferenceScore) == "" {
		settings.InterProUncertainReferenceScore = "5"
	}
	if strings.TrimSpace(settings.InterProMissingReferencePenalty) == "" {
		settings.InterProMissingReferencePenalty = "80"
	}
	if strings.TrimSpace(settings.InterProCoverageReferenceDivisor) == "" {
		settings.InterProCoverageReferenceDivisor = "10"
	}
	if strings.TrimSpace(settings.UniProtAccessionReferenceScore) == "" {
		settings.UniProtAccessionReferenceScore = "25"
	}
	if strings.TrimSpace(settings.UniProtReviewedReferenceScore) == "" {
		settings.UniProtReviewedReferenceScore = "25"
	}
	if strings.TrimSpace(settings.UniProtAnnotationReferenceScore) == "" {
		settings.UniProtAnnotationReferenceScore = "10"
	}
	if strings.TrimSpace(settings.FamilySemanticReferenceScore) == "" {
		settings.FamilySemanticReferenceScore = "20"
	}
	if strings.TrimSpace(settings.FragmentReferencePenaltyMultiplier) == "" {
		settings.FragmentReferencePenaltyMultiplier = "10"
	}
	if strings.TrimSpace(settings.SequenceCautionReferencePenaltyMultiplier) == "" {
		settings.SequenceCautionReferencePenaltyMultiplier = "5"
	}
	if strings.TrimSpace(settings.LengthNearDistancePercent) == "" {
		settings.LengthNearDistancePercent = "10"
	}
	if strings.TrimSpace(settings.LengthNearReferenceScore) == "" {
		settings.LengthNearReferenceScore = "20"
	}
	if strings.TrimSpace(settings.LengthAcceptableDistancePercent) == "" {
		settings.LengthAcceptableDistancePercent = "30"
	}
	if strings.TrimSpace(settings.LengthAcceptableReferenceScore) == "" {
		settings.LengthAcceptableReferenceScore = "8"
	}
	if strings.TrimSpace(settings.LengthFarDistancePercent) == "" {
		settings.LengthFarDistancePercent = "60"
	}
	if strings.TrimSpace(settings.LengthFarReferencePenalty) == "" {
		settings.LengthFarReferencePenalty = "20"
	}
	return settings
}

func normalizeTUIFamilyBlastSettings(settings FamilyBlastSettings) FamilyBlastSettings {
	if strings.TrimSpace(settings.MinimumGroupSize) == "" {
		settings.MinimumGroupSize = "2"
	}
	if strings.TrimSpace(settings.RankingTieBreakerOrder) == "" {
		settings.RankingTieBreakerOrder = model.DefaultFamilyRankingOrder
	}
	if settings.PrependOnlyFirstQuery {
		settings.PrependOnlyFirstQuery = true
	}
	return settings
}

func familyBlastHelpPages() []localizedHelpPage {
	text := strings.TrimSpace(`Family BLAST is for grouped query sets such as NAME1, NAME2, NAME3, and NAME4 where several proteins represent one functional family.

The BLAST jobs still run per query, but review and export can be grouped by detected family prefix.

The settings are split into grouping and merging. Grouping puts related query members into one family result. Merging is a separate default-on option that removes duplicate same-target rows inside that grouped family result.

Enable Family BLAST mode turns this grouped workflow on. If it is off, the batch behaves like normal multi-file BLAST and each query remains separate.

Group queries by detected family prefix derives a family name from the query label without changing the original label.

Ignore suffix after member number before grouping is on by default and helps labels such as IRX10-like group with IRX10 and other IRX members.

Merge duplicate target rows removes duplicate targets inside one family. If you turn it off, the family still stays grouped and all member hit rows are kept.

When merging is on, keep the strongest row chooses the preferred row for duplicated targets.

minimum queries per group controls how many query members must share a family prefix before Family BLAST is offered. The default is 2.

This mode does not require UniProt or InterPro, but external references still make grouped review and filtering more useful.`)
	return []localizedHelpPage{
		{
			Label:    "English",
			Shortcut: "1",
			Title:    "Family BLAST help",
			Text:     text,
		},
		{
			Label:    "Chinese",
			Shortcut: "2",
			Title:    "Family BLAST help",
			Text:     text,
		},
		{
			Label:    "Japanese",
			Shortcut: "3",
			Title:    "Family BLAST help",
			Text:     text,
		},
	}
}

func blastFilterHelpPages() []localizedHelpPage {
	return []localizedHelpPage{
		{
			Label:    "English",
			Shortcut: "1",
			Title:    "BLAST filter help",
			Text: strings.TrimSpace(`The BLAST filter is an automatic uncheck suggestion for result tables. It does not delete rows and it does not lock the selection. After applying it, rows suggested for removal are unchecked and their row numbers are shown in red, so you can still manually re-check anything that looks biologically meaningful.

The filter is available only when all external references are enabled for the BLAST run, because the default judgment depends on the original BLAST columns plus UniProt and InterPro evidence.

min identity (%) is an optional extra hard rule for removing weak local similarity. The default is 0, meaning identity does not reject rows by itself. Set a value such as 30% when you want BLAST similarity strength to become a hard cutoff in addition to reference evidence.

min align/query coverage (%) is an optional extra hard rule for removing hits that align only a small part of the query. The default is 0, meaning query coverage does not reject rows by itself. Turn it on when you specifically want to remove short local alignments before manual review.

max E-value is an optional extra hard rule for removing statistically weak BLAST hits. The default is 0, meaning E-value does not reject rows by itself. A strict value such as 1e-30 can be enabled for narrower follow-up passes, and it remains generic rather than tied to any species, pathway, or gene family.

target_length / UniProt canonical length range checks whether the original database target protein length is plausible compared with the UniProt canonical reference. The default 70-130% range is meant to catch clearly truncated or overly extended mappings without forcing every isoform to be exactly the same length. Require length ratio data is on by default, so rows without a UniProt canonical length ratio are treated as insufficiently supported instead of unknown-pass.

Require UniProt accession is off by default. Turn it on only when missing UniProt mapping should be treated as a failure in your current dataset.

Prefer UniProt reviewed entries adds positive score for Swiss-Prot reviewed records. It is not a hard default rejection, because many plant proteins are valid but still unreviewed.

Reject UniProt fragment entries removes rows mapped to UniProt fragment records. This helps avoid sequences that look homologous only because the reference itself is incomplete.

Reject UniProt sequence cautions removes rows with UniProt sequence caution text. It is off by default because caution notes need manual interpretation.

InterPro conserved region status is the most important external evidence for preserved conserved sequence/domain support. By default, conserved-region evidence is required: present and partial are kept, while missing, uncertain, and blank status are suggested for removal.

min InterPro coverage (%) is optional. Leave it at 0 to avoid using a numeric coverage cutoff; set it when you want InterPro coverage to act as an extra hard threshold. Require InterPro coverage when used controls the missing-data behavior for that threshold: if it is on, rows without a numeric InterPro coverage value fail once the coverage threshold is enabled.

Keep best isoform per target gene collapses transcript isoforms for the same target gene and keeps the strongest row by external-reference evidence, identity, coverage, and E-value. This is on by default because homolog review is usually clearer at the gene-candidate level before you inspect individual transcript isoforms.

Keep only top hits per query limits the number of surviving candidates after scoring. It is useful for very large BLAST tables but is off by default because gene-family expansion and recent duplication are often biologically meaningful.

Use soft evidence score turns on a weighted score in addition to hard rules. The default workflow uses hard rules only; enable scoring when you want reviewed status, annotation richness, and InterPro strength to contribute to a combined confidence threshold.

The score and ranking controls expose every internal value used by the filter. Soft-score weights set how much identity, query coverage, length ratio, InterPro present/partial/coverage, reviewed UniProt, annotation richness, fragments, and sequence cautions contribute when soft scoring is enabled. Reference-score controls set how duplicate isoforms and top-hit limiting rank otherwise similar rows, including InterPro status scores, coverage divisor, UniProt evidence scores, fragment/caution penalty multipliers, and length-distance bands. The tie-break order field accepts comma-separated items: score, identity, coverage, reference, evalue, bitscore. The matching checkboxes decide whether each item is active.

A practical default interpretation for pathway-family work is: remove rows with missing or abnormal canonical-length evidence, UniProt fragment warnings, or missing/uncertain/blank InterPro conserved-region evidence; keep present/partial conserved-domain rows visible for manual review. Identity, query coverage, and E-value remain available as optional stricter follow-up filters.`),
		},
		{
			Label:    "中文",
			Shortcut: "2",
			Title:    "BLAST 筛选器帮助",
			Text: strings.TrimSpace(`BLAST 筛选器是结果表格里的“自动取消勾选建议”。它不会删除行，也不会锁定选择状态。应用后，被建议移除的行会自动取消勾选，行号显示为红色；你仍然可以手动把任何看起来有生物学意义的行重新勾选回来。

只有 BLAST 运行启用了全部外部参考器时，筛选器才可用，因为默认判断依赖原始 BLAST 列、UniProt 证据和 InterPro 证据一起判断。

min identity (%) 是可选的额外硬阈值，用来去掉局部相似性太弱的命中。默认是 0，表示 identity 不会单独导致取消勾选。需要让 BLAST 相似性强度也变成硬筛选时，可以设成 30% 之类的值。

min align/query coverage (%) 是可选的额外硬阈值，用来去掉只覆盖 query 很小一部分的命中。默认是 0，表示 query coverage 不会单独导致取消勾选。需要在人工检查前先去掉短局部比对时再开启。

max E-value 是可选的额外硬阈值，用来去掉统计显著性不够强的 BLAST 命中。默认是 0，表示 E-value 不会单独导致取消勾选。需要更窄的后续筛选时可以设成 1e-30 之类的严格值；这个阈值仍然是通用的，不绑定任何物种、通路或基因家族。

target_length / UniProt canonical length range 用来判断原始数据库里的目标蛋白长度相对 UniProt canonical 参考是否合理。默认 70-130%，目的是抓住明显截短或明显过长的映射，同时不强迫所有 isoform 都完全等长。Require length ratio data 默认开启，所以没有 UniProt canonical length ratio 的行会被视为证据不足，而不是 unknown 后默认通过。

Require UniProt accession 默认关闭。只有在你的当前数据集中，缺少 UniProt 映射本身就应该被视为失败时，才建议打开。

Prefer UniProt reviewed entries 会给 Swiss-Prot reviewed 条目加分。它默认不是硬性剔除，因为很多植物蛋白是可信的，但仍然处于 unreviewed 状态。

Reject UniProt fragment entries 会移除映射到 UniProt fragment 记录的行。这有助于避免参考记录本身不完整导致的假阳性。

Reject UniProt sequence cautions 会移除带有 UniProt sequence caution 文本的行。默认关闭，因为 caution 的具体含义通常需要人工解释。

InterPro conserved region status 是判断保存配列、保守结构域或保守家族证据是否保留的最重要外部证据。默认要求必须有保守区域证据：present 和 partial 保留，missing、uncertain 和空状态都会建议移除。

min InterPro coverage (%) 是可选项。保持 0 表示不用数值覆盖度作为硬阈值；如果希望 InterPro coverage 也参与硬筛选，可以设置一个具体比例。Require InterPro coverage when used 控制这个阈值开启后的缺失数据处理：打开时，没有数值型 InterPro coverage 的行会直接不通过这个阈值。

Keep best isoform per target gene 会把同一目标基因的多个转录本 isoform 折叠为一条最佳行，优先保留外部参考证据、identity、coverage 和 E-value 最强的记录。默认开启，因为同源候选的第一轮检查通常先看基因候选层面，再回头检查具体转录本 isoform。

Keep only top hits per query 会在打分后限制每个 query 保留的候选数。它适合非常大的 BLAST 表，但默认关闭，因为基因家族扩张和近期复制经常有真实生物学意义。

Use soft evidence score 会在硬规则之外启用加权评分。默认流程只使用硬规则；当你希望 reviewed 状态、注释丰富度和 InterPro 强度组成一个综合置信度阈值时，可以打开评分。

Score 和 ranking 控制项会暴露筛选器内部用到的全部数值。Soft-score weights 决定开启软评分后 identity、query coverage、长度比例、InterPro present/partial/coverage、UniProt reviewed、注释丰富度、fragment 和 sequence caution 各自怎样加分或扣分。Reference-score 控制项决定同一目标基因 isoform 去重和 top-hit 限制时，类似记录之间如何排序，包括 InterPro 状态分、coverage divisor、UniProt 证据分、fragment/caution 惩罚倍率、以及长度距离分段。tie-break order 输入框接受逗号分隔的项目：score, identity, coverage, reference, evalue, bitscore。旁边的复选框决定每一项是否启用。

对功能通路家族研究来说，默认理解可以是：移除缺少或异常的 canonical length 证据、UniProt fragment 警告、或 InterPro 保存区域证据 missing/uncertain/空的行；present/partial 的保守结构域行保留下来人工检查。identity、query coverage 和 E-value 仍然可以作为后续更严格筛选的可选条件。`),
		},
		{
			Label:    "日本語",
			Shortcut: "3",
			Title:    "BLAST フィルターヘルプ",
			Text: strings.TrimSpace(`BLAST フィルターは、結果表で使う「自動チェック解除の提案」です。行を削除せず、選択状態を固定するものでもありません。適用後、除外候補の行は自動的にチェック解除され、行番号が赤で表示されます。その後でも、生物学的に意味がありそうな行は手動で再チェックできます。

このフィルターは、BLAST 実行で外部参照がすべて有効な場合だけ使えます。既定の判定が、元の BLAST 列、UniProt 証拠、InterPro 証拠を合わせて使うためです。

min identity (%) は、局所類似性が弱いヒットを除くための任意の追加 hard rule です。既定値は 0 で、identity だけでは行を除外しません。BLAST similarity の強さも硬い条件にしたい場合に、30% などの値を設定します。

min align/query coverage (%) は、query の一部だけにしかアラインしないヒットを除くための任意の追加 hard rule です。既定値は 0 で、query coverage だけでは行を除外しません。短い局所アラインメントを手動確認の前に落としたい場合に有効にします。

max E-value は、統計的に弱い BLAST ヒットを除くための任意の追加 hard rule です。既定値は 0 で、E-value だけでは行を除外しません。1e-30 のような厳しい値は、より狭い follow-up pass で有効にできます。この閾値も特定の種、経路、遺伝子ファミリーには結び付きません。

target_length / UniProt canonical length range は、元データベースのターゲットタンパク質長が UniProt canonical 参照と比べて妥当かを確認します。既定の 70-130% は、明らかな短縮や過度な延長を検出しつつ、すべての isoform に完全な同長性を要求しないための範囲です。Require length ratio data は既定で有効なので、UniProt canonical length ratio がない行は unknown-pass ではなく証拠不足として扱います。

Require UniProt accession は既定で無効です。現在のデータセットで UniProt マッピング欠如そのものを失敗扱いにしたい場合だけ有効にしてください。

Prefer UniProt reviewed entries は Swiss-Prot reviewed レコードに加点します。これは既定では硬い除外条件ではありません。植物タンパク質には妥当でも unreviewed のままのものが多いためです。

Reject UniProt fragment entries は UniProt fragment レコードに対応する行を除きます。参照自体が不完全なために生じる紛らわしいヒットを減らします。

Reject UniProt sequence cautions は UniProt の sequence caution テキストを持つ行を除きます。caution の意味は個別確認が必要なことが多いため、既定では無効です。

InterPro conserved region status は、保存配列、保存ドメイン、保存ファミリーの証拠が残っているかを見る最重要の外部証拠です。既定では保存領域証拠を必須とし、present と partial を残し、missing、uncertain、空状態は除外候補にします。

min InterPro coverage (%) は任意項目です。0 のままなら数値 coverage を硬い閾値にしません。InterPro coverage も厳密に使いたい場合に値を設定します。Require InterPro coverage when used は、この閾値を有効にしたときの欠損データ処理を決めます。有効な場合、数値 InterPro coverage がない行はこの閾値を満たさないものとして扱われます。

Keep best isoform per target gene は、同じターゲット遺伝子の複数 transcript isoform を 1 つにまとめ、外部参照証拠、identity、coverage、E-value が最も強い行を残します。ホモログ候補の一次確認では、まず gene candidate レベルで整理してから各 transcript isoform を確認する方が扱いやすいため、既定で有効です。

Keep only top hits per query は、スコアリング後に query ごとの残存候補数を制限します。非常に大きな BLAST 表では便利ですが、遺伝子ファミリー拡大や最近の重複が生物学的に重要なことがあるため、既定では無効です。

Use soft evidence score は硬いルールに加えて加重スコアを使います。既定ワークフローは硬いルール中心です。reviewed 状態、注釈量、InterPro 証拠の強さを総合的な信頼度閾値にしたい場合に有効にします。

Score と ranking のコントロールは、フィルター内部で使うすべての数値を公開します。Soft-score weights は、soft scoring 有効時に identity、query coverage、length ratio、InterPro present/partial/coverage、UniProt reviewed、annotation richness、fragment、sequence caution がどれだけ加点または減点されるかを決めます。Reference-score controls は、同一ターゲット遺伝子 isoform の整理や top-hit 制限で似た行を並べ替えるための値です。InterPro status score、coverage divisor、UniProt evidence score、fragment/caution penalty multiplier、length-distance band を含みます。tie-break order 欄には、score, identity, coverage, reference, evalue, bitscore をカンマ区切りで指定できます。対応するチェックボックスで各項目を有効または無効にします。

機能経路ファミリー研究での実用的な既定解釈は、canonical length 証拠がないまたは異常、UniProt fragment 警告がある、または InterPro 保存領域証拠が missing/uncertain/空の行を除外候補にし、present/partial の保存ドメイン行を人が確認できるよう残す、というものです。identity、query coverage、E-value は、より厳しい後続フィルターとして任意に使えます。`),
		},
	}
}

func motifCheckerHelpPages() []localizedHelpPage {
	return []localizedHelpPage{
		{
			Label:    "English",
			Shortcut: "1",
			Title:    "Motif checker help",
			Text: strings.TrimSpace(`The motif checker is disabled by default. Enter one or more motifs separated by an English comma (,) or Chinese comma (，). Each motif is searched independently anywhere in the complete BLAST hit protein sequence.

Literal residues match exactly. X matches one non-gap residue. -, －, and − match one gap. ... matches zero or more sequence characters (including gaps). [A/B] and (A/B) mean A or B; compact alternatives such as [ABC] mean A, B, or C. Full-width bracket and slash forms are accepted like the MSA Finder syntax. For example, EXXR...P(E/F)R...R matches EXXR, then any-length sequence, then PE or PF followed by R, then any-length sequence and a final R.

The phgo_motif_matches column lists the 1-based numbers of completely matched motifs. For example, 1,3 means motifs 1 and 3 matched. No match is blank. The cell becomes green only when every configured motif matched; a partial set keeps the normal text color.`),
		},
		{
			Label:    "中文",
			Shortcut: "2",
			Title:    "Motif 检查器帮助",
			Text: strings.TrimSpace(`Motif 检查器默认不勾选。多个 motif 用英文逗号 , 或中文逗号 ， 分隔；程序会在每条 BLAST 命中蛋白的完整序列中分别查找每个 motif。

普通氨基酸字母必须完全匹配。X 匹配一个非 gap 残基；-、－、− 匹配一个 gap；... 匹配零个或任意多个序列字符（包括 gap）；[A/B] 和 (A/B) 表示 A 或 B；[ABC] 表示 A、B、C 中任意一个。支持与 MSA Finder 相同的全角括号和分隔符形式。例如 EXXR...P(E/F)R...R 可匹配 EXXR、任意长度序列、PE/PF 后的 R、任意长度序列以及末尾 R。

phgo_motif_matches 列显示完全匹配的 motif 序号，从 1 开始。例如 1,3 表示第 1 和第 3 个 motif 匹配。一个都没匹配时为空。只有所有配置的 motif 全部匹配时单元格才显示绿色；部分匹配仍显示序号，但保持普通颜色。`),
		},
		{
			Label:    "日本語",
			Shortcut: "3",
			Title:    "Motif checker ヘルプ",
			Text: strings.TrimSpace(`Motif checker は既定でオフです。複数の motif は , または ， で区切り、各 motif を BLAST hit protein の完全配列内で個別に検索します。

通常の残基文字は完全一致です。X は gap 以外の 1 残基、-・－・− は 1 gap、... は gap を含む 0 個以上の配列文字、[A/B] と (A/B) は A または B を表します。[ABC] は A・B・C のいずれかです。MSA Finder と同じ全角記号も使用できます。

phgo_motif_matches 列は完全一致した motif の 1 始まり番号を表示します。たとえば 1,3 は motif 1 と 3 の一致です。一致なしは空欄です。設定したすべての motif が一致した場合だけ緑色になり、部分一致は通常色のまま番号を表示します。`),
		},
	}
}

func interProParameterHelpPagesLegacy() []localizedHelpPage {
	return []localizedHelpPage{
		{
			Label:    "English",
			Shortcut: "1",
			Title:    "InterPro parameter help",
			Text: strings.TrimSpace(`InterPro comparison controls apply only to the seven active InterPro annotation columns. The legacy conserved-region status field is retained for old snapshots but is not executed or displayed in new BLAST tables.

Use Pfam accession match gives the strongest evidence weight. Pfam accessions are stable member-database identifiers for protein families and domains. When a query match and a hit match share a Pfam accession, the hit is very likely to preserve the same conserved family/domain signal.

Use InterPro accession match compares InterPro entry accessions such as IPR identifiers. This is broader than Pfam because InterPro integrates multiple member databases, and it can confirm that two proteins belong to the same integrated domain, family, repeat, site, or homologous superfamily entry.

Use member signature accession match compares the underlying member-database signatures reported by InterPro. This helps when the integrated InterPro accession is absent or broad, but the same HMM/signature evidence is still present.

Use entry type agreement requires compatible InterPro entry types when scoring matches. The accepted conserved types are domain, family, homologous_superfamily, repeat, and site; this reduces false support from unrelated annotation categories.

Use entry name agreement adds a weak supporting check using the InterPro entry name. It is disabled by default because names can be broad, edited over time, or shared by related but not identical functional groups.

Use coverage thresholds makes present and partial depend on how much conserved-region span is covered. With a query template, coverage is calculated against matched query conserved-region span. Without a query template, the best conserved match coverage on the hit is used.

Use match-region evidence adds support when both query and hit have actual InterPro coordinate regions. It is a weak evidence item, but it helps distinguish real localized conserved regions from accession-only annotations.

present min coverage (%) is the minimum conserved-region coverage required for present. The default is 70, meaning the hit must preserve most of the expected conserved span before it is treated as present.

partial min coverage (%) is the minimum conserved-region coverage required for partial. The default is 25, allowing weaker but still meaningful conserved evidence to be marked as partial instead of missing.

present min matched items is the minimum number of conserved evidence items required for present. The default is 1 because many pathway enzymes have one dominant conserved family/domain that is sufficient for a first-pass reference judgment.

partial min matched items is the minimum number of conserved evidence items required for partial. The default is 1, so a single credible but incomplete conserved match can remain visible as partial for manual review.`),
		},
		{
			Label:    "中文",
			Shortcut: "2",
			Title:    "InterPro 参数帮助",
			Text: strings.TrimSpace(`InterPro 对比开关只作用于七个活动 InterPro 注释列。旧的 conserved region status 字段仅为历史快照保留，新 BLAST 表格不会执行或显示它。

Use Pfam accession match 是权重最高的证据项。Pfam accession 是蛋白家族和结构域的稳定成员数据库编号。如果 query 与 hit 共享同一个 Pfam accession，通常说明 hit 保留了相同的保守家族或结构域信号。

Use InterPro accession match 会比较 InterPro 条目 accession，例如 IPR 编号。它比 Pfam 更宽，因为 InterPro 整合多个成员数据库；如果两个蛋白共享同一个 InterPro 条目，可以支持它们属于同一个整合后的结构域、家族、repeat、site 或同源超家族。

Use member signature accession match 会比较 InterPro 返回的底层成员数据库 signature。它适合在 InterPro accession 缺失或过宽时使用，只要相同的 HMM/signature 证据仍然存在，就能提供支持。

Use entry type agreement 会在打分时要求 InterPro 条目类型相容。默认认为可用于保守区域判断的类型包括 domain、family、homologous_superfamily、repeat 和 site；这样可以减少不相关注释类型造成的误判。

Use entry name agreement 会使用 InterPro 条目名称作为较弱的辅助证据。它默认关闭，因为名称可能比较宽泛、会随数据库更新调整，或者被相近但并不完全相同的功能群共享。

Use coverage thresholds 会让 present 和 partial 依赖保守区域覆盖比例。有 query 模板时，覆盖度根据命中的 query 保守区域跨度计算；没有 query 模板时，会使用 hit 自身最佳保守匹配区域的覆盖度。

Use match-region evidence 会在 query 和 hit 都有实际 InterPro 坐标区域时增加支持。它是较弱证据，但能帮助区分真实的局部保守区域和只有 accession 的注释。

present min coverage (%) 是判定 present 所需的最低保守区域覆盖比例。默认值是 70，表示 hit 需要保留大部分预期保守区域跨度，才会被视为 present。

partial min coverage (%) 是判定 partial 所需的最低保守区域覆盖比例。默认值是 25，用来把较弱但仍有意义的保守证据标记为 partial，而不是 missing。

present min matched items 是判定 present 所需的最少保守证据项数量。默认值是 1，因为很多通路酶只有一个主要保守家族或结构域，对第一轮参考判断通常已经足够。

partial min matched items 是判定 partial 所需的最少保守证据项数量。默认值是 1，因此一个可信但不完整的保守匹配也会以 partial 保留下来，方便人工检查。`),
		},
		{
			Label:    "日本語",
			Shortcut: "3",
			Title:    "InterPro パラメータヘルプ",
			Text: strings.TrimSpace(`InterPro の比較スイッチは 7 つの有効な InterPro 注釈列だけに適用されます。旧 conserved region status フィールドは過去のスナップショット互換性のために保持されますが、新しい BLAST 表では実行も表示もされません。

Use Pfam accession match は最も強い証拠として扱われます。Pfam accession はタンパク質ファミリーやドメインの安定したメンバーデータベース ID です。query と hit が同じ Pfam accession を共有する場合、hit は同じ保存ファミリーまたはドメインのシグナルを保持している可能性が高くなります。

Use InterPro accession match は IPR などの InterPro エントリー accession を比較します。InterPro は複数のメンバーデータベースを統合しているため Pfam より広い証拠であり、2 つのタンパク質が同じ統合ドメイン、ファミリー、リピート、サイト、または相同スーパーファミリーに属することを確認できます。

Use member signature accession match は InterPro が返す下位メンバーデータベースの signature を比較します。InterPro accession がない、または広すぎる場合でも、同じ HMM/signature 証拠が残っていれば補助証拠になります。

Use entry type agreement はマッチを評価するときに InterPro エントリータイプの一致を考慮します。保存領域判定に使う既定タイプは domain、family、homologous_superfamily、repeat、site で、無関係な注釈カテゴリによる誤判定を減らします。

Use entry name agreement は InterPro エントリー名を弱い補助証拠として使います。名称は広すぎる場合があり、更新で変わることもあり、近縁だが同一ではない機能群で共有されることもあるため、既定では無効です。

Use coverage thresholds は present と partial の判定を保存領域のカバレッジに依存させます。query テンプレートがある場合は、マッチした query 保存領域の長さに対するカバレッジを使います。query テンプレートがない場合は、hit 上の最良の保存マッチのカバレッジを使います。

Use match-region evidence は query と hit の両方に InterPro の座標領域がある場合に補助証拠を追加します。弱い証拠ですが、実際の局所的保存領域と accession だけの注釈を区別する助けになります。

present min coverage (%) は present と判定するために必要な保存領域カバレッジの下限です。既定値は 70 で、hit が期待される保存領域の大部分を保持している場合に present とみなします。

partial min coverage (%) は partial と判定するために必要な保存領域カバレッジの下限です。既定値は 25 で、弱いが意味のある保存証拠を missing ではなく partial として残します。

present min matched items は present と判定するために必要な保存証拠項目数の下限です。既定値は 1 です。多くの経路酵素では主要な保存ファミリーまたはドメインが 1 つあれば、初期の参照判定として十分な場合があります。

partial min matched items は partial と判定するために必要な保存証拠項目数の下限です。既定値は 1 で、信頼できるが不完全な保存マッチを partial として残し、人が確認できるようにします。`),
		},
	}
}

func interProParameterHelpPages() []localizedHelpPage {
	return []localizedHelpPage{
		{Label: "English", Shortcut: "1", Title: "InterPro comparison help", Text: "InterPro enrichment keeps seven active columns and also looks up the original query. The comparison switch is on by default. Exact values are green, supersets or compatible shared regions are yellow, identical region projects with different lengths are red, and 100% coverage is green. Turning the switch off keeps the InterPro data but removes comparison colors. The legacy conserved-region status field is not executed or displayed."},
		{Label: "中文", Shortcut: "2", Title: "InterPro 对比帮助", Text: "InterPro enrichment 保留七个活动列，并同时查询 BLAST 原序列。对比开关默认开启：完全相同为绿色，包含原序列全部内容但多出项目或共享区域长度相同为黄色，区域项目相同但长度不同为红色，coverage 为 100% 时为绿色。关闭开关后仍保留 InterPro 数据，只移除颜色。旧 conserved-region status 字段不会执行或显示。"},
		{Label: "日本語", Shortcut: "3", Title: "InterPro 比較ヘルプ", Text: "InterPro enrichment は 7 つの有効な列を保持し、元の BLAST query も検索します。比較スイッチは既定でオンです。完全一致は緑、query の全項目を含む追加項目または同じ長さの共有領域は黄、同じ領域項目で長さが異なる場合は赤、coverage 100% は緑です。オフにしても InterPro データは残り、色だけが消えます。旧 conserved-region status は実行も表示もされません。"},
	}
}

func actionCloseValue(actions []Action) string {
	for _, action := range actions {
		if actionLooksLikeClose(action.Label, action.Value) {
			return action.Value
		}
	}
	return ""
}

func actionLooksLikeClose(label string, value string) bool {
	label = strings.ToLower(strings.TrimSpace(label))
	value = strings.ToLower(strings.TrimSpace(value))
	return label == "close" || value == "close"
}

func RunTaskValue[T any](page TaskPage, task func(update func(string)) (T, error)) (T, error) {
	return runTaskValue(page, func(ctx context.Context, update func(string)) (T, error) {
		return task(update)
	})
}

func runTaskValue[T any](page TaskPage, task func(ctx context.Context, update func(string)) (T, error)) (T, error) {
	return runTaskValueInMainProcess(page, task)
}

func RunProgressTaskValue[T any](page TaskPage, task func(update func(current int, message string)) (T, error)) (T, error) {
	return runProgressTaskValue(page, func(ctx context.Context, update func(current int, message string)) (T, error) {
		return task(update)
	})
}

func runProgressTaskValue[T any](page TaskPage, task func(ctx context.Context, update func(current int, message string)) (T, error)) (T, error) {
	return runProgressTaskValueInMainProcess(page, task)
}

func pageBreadcrumb(fallback string, path []string) string {
	if len(path) == 0 {
		return fallback
	}
	return strings.Join(path, " > ")
}

func setFocusBorder(box *tview.Box, focused bool) {
	if box == nil {
		return
	}
	if focused {
		box.SetBorderColor(colorAction)
		box.SetTitleColor(colorAction)
		return
	}
	box.SetBorderColor(tview.Styles.BorderColor)
	box.SetTitleColor(tview.Styles.TitleColor)
}

func attachFocusBorder(box *tview.Box) {
	if box == nil {
		return
	}
	box.SetFocusFunc(func() {
		setFocusBorder(box, true)
	})
	box.SetBlurFunc(func() {
		setFocusBorder(box, false)
	})
}

func normalizeSelection(values []bool, size int, defaultValue bool) []bool {
	out := make([]bool, size)
	for i := range out {
		out[i] = defaultValue
	}
	copy(out, values)
	return out
}

func blastRunSelectionControlModeForTableClick(row int, firstDataRow int) int {
	if row >= 0 && row < firstDataRow {
		return 1
	}
	return 0
}

func rowSelectionAliasLabels(choices RowAliasChoices) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(choices.Aliases)+1)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	add(choices.LabelName)
	for _, alias := range choices.Aliases {
		add(alias)
	}
	return out
}

func rowSelectionAliasOverlayHeight(aliasCount int) int {
	return minInt(rowSelectionDetailModalHeight, maxInt(12, aliasCount+8))
}

func cloneBoolMatrix(values [][]bool) [][]bool {
	out := make([][]bool, len(values))
	for i := range values {
		out[i] = append([]bool(nil), values[i]...)
	}
	return out
}

func setAll(values []bool, value bool) {
	for i := range values {
		values[i] = value
	}
}

func rowSelectionGroups(rows []TableRow, labels []string) []rowSelectionGroup {
	groups := make([]rowSelectionGroup, 0)
	groupIndex := map[string]int{}
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if _, ok := groupIndex[label]; ok {
			continue
		}
		groupIndex[label] = len(groups)
		groups = append(groups, rowSelectionGroup{Label: label, Explicit: true})
	}
	for i, row := range rows {
		label := strings.TrimSpace(row.Group)
		if label == "" {
			continue
		}
		index, ok := groupIndex[label]
		if !ok {
			index = len(groups)
			groupIndex[label] = index
			groups = append(groups, rowSelectionGroup{Label: label})
		}
		groups[index].Rows = append(groups[index].Rows, i)
	}
	return groups
}

func compareRowOrder(rows []TableRow, leftIndex int, rightIndex int, sortState TableSort) int {
	var cmp int
	if sortState.Column == -1 {
		cmp = leftIndex - rightIndex
	} else {
		left, right := "", ""
		if sortState.Column < len(rows[leftIndex].Cells) {
			left = rows[leftIndex].Cells[sortState.Column]
		}
		if sortState.Column < len(rows[rightIndex].Cells) {
			right = rows[rightIndex].Cells[sortState.Column]
		}
		cmp = compareTableValues(left, right)
		if cmp == 0 {
			cmp = leftIndex - rightIndex
		}
	}
	if sortState.Direction == SortDescending {
		cmp = -cmp
	}
	return cmp
}

func SortedTableRowOrder(rows []TableRow, sortState TableSort) []int {
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return compareRowOrder(rows, order[i], order[j], sortState) < 0
	})
	return order
}

func (t *rowSelectionTable) Draw(screen tcell.Screen) {
	t.normalizeHorizontalOffset(screen)
	t.Table.Draw(screen)
	t.drawHeaderDivider(screen)
}

func (t *rowSelectionTable) normalizeHorizontalOffset(screen tcell.Screen) {
	columns := t.GetColumnCount()
	if columns <= rowSelectionFirstDataColumn {
		return
	}
	_, columnOffset := t.GetOffset()
	if columnOffset < 0 {
		rowOffset, _ := t.GetOffset()
		t.SetOffset(rowOffset, 0)
		columnOffset = 0
	}
	maxOffset := columns - rowSelectionFirstDataColumn - 1
	if maxOffset < 0 {
		maxOffset = 0
	}
	if columnOffset > maxOffset {
		rowOffset, _ := t.GetOffset()
		t.SetOffset(rowOffset, maxOffset)
	}
}

func (t *rowSelectionTable) drawHeaderDivider(screen tcell.Screen) {
	innerX, innerY, innerWidth, _ := t.GetInnerRect()
	if innerWidth <= 0 {
		return
	}
	dividerRow := t.dividerRow
	if dividerRow <= 0 {
		dividerRow = rowSelectionDividerRow
	}
	dividerY := innerY + dividerRow
	_, screenHeight := screen.Size()
	if dividerY < 0 || dividerY >= screenHeight {
		return
	}
	style := tcell.StyleDefault.Foreground(colorInactiveText).Background(tview.Styles.PrimitiveBackgroundColor)
	for x := innerX; x < innerX+innerWidth; x++ {
		screen.SetContent(x, dividerY, tview.Borders.Horizontal, nil, style)
	}
}

func (t *rowSelectionTable) tableColumnWidth(column int) int {
	if t != nil && column >= 0 && column < len(t.columnWidths) && t.columnWidths[column] > 0 {
		return t.columnWidths[column]
	}
	if t == nil {
		return 0
	}
	return tableColumnWidth(t.Table, column)
}

func tableColumnWidth(table *tview.Table, column int) int {
	width := 0
	rows := table.GetRowCount()
	for row := 0; row < rows; row++ {
		for _, line := range strings.Split(table.GetCell(row, column).Text, "\n") {
			cellWidth := tview.TaggedStringWidth(line)
			if cellWidth > width {
				width = cellWidth
			}
		}
	}
	return width
}

func rowSelectionColumnWidths(columns []TableColumn, rows []TableRow, layout rowSelectionLayout, includeGroups bool) []int {
	widths := make([]int, len(columns)+rowSelectionFirstDataColumn)
	widths[0] = taggedPaddedWidth("[x]")
	widths[1] = taggedPaddedWidth("row" + rowSelectionSortArrow(SortDescending))
	if maxRowWidth := taggedPaddedWidth(strconv.Itoa(len(rows))); maxRowWidth > widths[1] {
		widths[1] = maxRowWidth
	}
	if layout.headerTwoLine {
		widths[0] = maxInt(widths[0], taggedPaddedWidth(""))
		widths[1] = maxInt(widths[1], taggedPaddedWidth(""))
	}
	for i, column := range columns {
		width := 0
		header, subheader := tableHeaderLines(firstNonEmptyText(column.Header, column.ID))
		for _, value := range []string{header + rowSelectionSortArrow(SortDescending), subheader} {
			if w := taggedPaddedWidth(value); w > width {
				width = w
			}
		}
		if column.Width > 0 && column.Width+4 > width {
			width = column.Width + 4
		}
		widths[i+rowSelectionFirstDataColumn] = width
	}
	for _, row := range rows {
		for i, value := range row.Cells {
			column := i + rowSelectionFirstDataColumn
			if column >= len(widths) {
				break
			}
			if width := taggedPaddedWidth(value); width > widths[column] {
				widths[column] = width
			}
		}
		if includeGroups && strings.TrimSpace(row.Group) != "" && rowSelectionFirstDataColumn < len(widths) {
			if width := taggedPaddedWidth(row.Group); width > widths[rowSelectionFirstDataColumn] {
				widths[rowSelectionFirstDataColumn] = width
			}
		}
	}
	for i := range widths {
		if widths[i] <= 0 {
			widths[i] = taggedPaddedWidth("")
		}
	}
	return widths
}

func taggedPaddedWidth(text string) int {
	if plainASCIIWidth, ok := plainASCIITerminalWidth(text); ok {
		return plainASCIIWidth + 4
	}
	return tview.TaggedStringWidth("  " + text + "  ")
}

func plainASCIITerminalWidth(text string) (int, bool) {
	for i := 0; i < len(text); i++ {
		// '[' may begin a tview color/style tag. Controls, DEL, and non-ASCII
		// bytes need the full grapheme/tag-aware width implementation.
		if text[i] < 0x20 || text[i] >= 0x7f || text[i] == '[' {
			return 0, false
		}
	}
	return len(text), true
}

func textViewLineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.ReplaceAll(text, "\r\n", "\n"), "\n") + 1
}

func paddedTableCell(text string) *tview.TableCell {
	return tview.NewTableCell("  " + text + "  ")
}

func tableHeaderText(text string) string {
	text = strings.TrimSpace(text)
	return text
}

func tableHeaderLines(text string) (string, string) {
	text = tableHeaderText(text)
	parts := strings.SplitN(text, "\n", 2)
	first := strings.TrimSpace(parts[0])
	if len(parts) == 1 {
		return first, ""
	}
	return first, strings.TrimSpace(parts[1])
}

func tableCellColor(column TableColumn, value string) tcell.Color {
	if column.ID == "phgo_motif_matches" && motif.AllMatched(value, column.MotifTotal) {
		return colorSelectionOn
	}
	if column.ID == "uniprot_reviewed" {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "reviewed":
			return colorSelectionOn
		case "unreviewed":
			return colorMuted
		}
	}
	return tview.Styles.PrimaryTextColor
}

func tableHeaderStyle(column TableColumn) tcell.Style {
	switch {
	case strings.EqualFold(strings.TrimSpace(column.ID), "display_name"):
		return tcell.StyleDefault.Foreground(colorTreeAction).Bold(true)
	case strings.EqualFold(column.Reference, "uniprot"):
		return tcell.StyleDefault.Foreground(colorMuted).Bold(true)
	case strings.EqualFold(column.Reference, "interpro"):
		return tcell.StyleDefault.Foreground(colorAccent).Bold(true)
	default:
		return tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Bold(true)
	}
}

func tableColumnUsesSpecialHeaderStyle(column TableColumn) bool {
	return strings.EqualFold(strings.TrimSpace(column.ID), "display_name") ||
		strings.EqualFold(column.Reference, "uniprot") ||
		strings.EqualFold(column.Reference, "interpro")
}

func columnHelpPages(column TableColumn) []localizedHelpPage {
	name := firstNonEmptyText(column.Header, column.ID)
	en, zh, ja := splitTrilingualHelp(column.Help)
	if strings.TrimSpace(en) == "" {
		en = fmt.Sprintf("Column `%s` in the current table. This column is shown so you can inspect the data at a glance, compare it across rows, and decide whether the current hit is worth closer review, export, or follow-up analysis.", name)
	}
	if strings.TrimSpace(zh) == "" {
		zh = fmt.Sprintf("当前表格中的 `%s` 列。显示这一列是为了让你快速查看数据、比较不同行之间的差异，并判断这个结果是否值得进一步检查、导出或继续分析。", name)
	}
	if strings.TrimSpace(ja) == "" {
		ja = fmt.Sprintf("現在の表にある `%s` 列です。この列は、データを一目で確認し、行どうしを比較し、現在の結果をさらに確認・出力・追加解析する価値があるか判断するために表示されます。", name)
	}
	return []localizedHelpPage{
		{Label: "English", Shortcut: "1", Title: "Column details", Text: columnHelpPageText("Column", name, column.ID, column.Reference, en)},
		{Label: "中文", Shortcut: "2", Title: "列标题详细信息", Text: columnHelpPageText("列", name, column.ID, column.Reference, zh)},
		{Label: "日本語", Shortcut: "3", Title: "列見出しの詳細", Text: columnHelpPageText("列", name, column.ID, column.Reference, ja)},
	}
}

func columnHelpPageText(columnLabel string, name string, id string, reference string, body string) string {
	lines := []string{
		columnLabel + ": " + strings.TrimSpace(name),
		"id: " + strings.TrimSpace(id),
	}
	if strings.TrimSpace(reference) != "" {
		lines = append(lines, "reference: "+strings.TrimSpace(reference))
	}
	lines = append(lines, "", strings.TrimSpace(body))
	return strings.Join(lines, "\n")
}

func splitTrilingualHelp(help string) (string, string, string) {
	help = strings.TrimSpace(help)
	if help == "" {
		return "", "", ""
	}
	markers := []struct {
		key    string
		prefix string
	}{
		{"en", "EN:"},
		{"zh", "中文："},
		{"zh", "中文:"},
		{"ja", "日本語："},
		{"ja", "日本語:"},
	}
	type match struct {
		key    string
		start  int
		prefix int
	}
	matches := []match{}
	for _, marker := range markers {
		if idx := strings.Index(help, marker.prefix); idx >= 0 {
			matches = append(matches, match{key: marker.key, start: idx, prefix: len(marker.prefix)})
		}
	}
	if len(matches) == 0 {
		return help, "", ""
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].start < matches[j].start })
	values := map[string]string{}
	for i, m := range matches {
		end := len(help)
		if i+1 < len(matches) {
			end = matches[i+1].start
		}
		if _, exists := values[m.key]; !exists {
			values[m.key] = strings.TrimSpace(help[m.start+m.prefix : end])
		}
	}
	return values["en"], values["zh"], values["ja"]
}

func tableTitleWithCount(title string, selected int, total int) string {
	title = trimColon(title)
	lineCount := tableLineCountLabel(selected, total)
	if title == "" {
		return lineCount
	}
	return fmt.Sprintf("%s (%s)", title, lineCount)
}

func tableLineCountLabel(selected int, total int) string {
	if selected < 0 {
		selected = 0
	}
	if total < 0 {
		total = 0
	}
	if selected > total {
		selected = total
	}
	return fmt.Sprintf("%d/%d lines", selected, total)
}

func blastRunSidebarLineCountLabel(selectedByRun [][]bool, items []BlastRunItem, index int) string {
	if index < 0 || index >= len(items) {
		return tableLineCountLabel(0, 0)
	}
	selected := 0
	if index < len(selectedByRun) {
		selected = countSelectedBools(selectedByRun[index])
	}
	return tableLineCountLabel(selected, len(items[index].Rows))
}

func blastRunSidebarPrimaryLabel(item BlastRunItem, index int, canvasMode bool) string {
	label := firstNonEmptyText(item.Label, item.AltLabel, fmt.Sprintf("query %d", index+1))
	if canvasMode {
		return fmt.Sprintf("[%d] %s", index+1, label)
	}
	return label
}

func countSelectedBools(values []bool) int {
	count := 0
	for _, ok := range values {
		if ok {
			count++
		}
	}
	return count
}

func displayModalValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "~"
	}
	return value
}

func fallbackDetailPages(columns []TableColumn, row TableRow, rowNumber int) []DetailPage {
	items := make([]DetailItem, 0, len(columns)+1)
	items = append(items, DetailItem{Label: "row", Value: fmt.Sprintf("%d", rowNumber)})
	for i, column := range columns {
		value := ""
		if i < len(row.Cells) {
			value = row.Cells[i]
		}
		items = append(items, DetailItem{
			Label: firstNonEmptyText(column.Header, column.ID),
			Value: displayModalValue(value),
		})
	}
	return []DetailPage{{Title: "Details", Items: items}}
}

func normalizeDetailPages(columns []TableColumn, row TableRow, rowNumber int) []DetailPage {
	if len(row.DetailPages) > 0 {
		pages := make([]DetailPage, 0, len(row.DetailPages))
		for i, page := range row.DetailPages {
			title := strings.TrimSpace(page.Title)
			if title == "" {
				title = fmt.Sprintf("Page %d", i+1)
			}
			items := make([]DetailItem, 0, len(page.Items))
			for _, item := range page.Items {
				items = append(items, DetailItem{
					Label:       strings.TrimSpace(item.Label),
					Value:       displayModalValue(item.Value),
					ActionLabel: strings.TrimSpace(item.ActionLabel),
					ActionHint:  strings.TrimSpace(item.ActionHint),
					ActionKey:   strings.TrimSpace(item.ActionKey),
					AutoLoad:    item.AutoLoad,
					Loading:     item.Loading,
				})
			}
			if len(items) == 0 {
				items = append(items, DetailItem{Label: "item", Value: "~"})
			}
			pages = append(pages, DetailPage{Title: title, Items: items})
		}
		if len(pages) > 0 {
			return pages
		}
	}
	if strings.TrimSpace(row.Detail) != "" {
		return []DetailPage{{
			Title: "Details",
			Items: []DetailItem{{Label: "details", Value: row.Detail}},
		}}
	}
	return fallbackDetailPages(columns, row, rowNumber)
}

func detailItemCopyValue(item DetailItem) string {
	return strings.TrimSpace(item.Value)
}

func detailItemActionText(item DetailItem) string {
	label := strings.TrimSpace(item.ActionLabel)
	if label == "" {
		return ""
	}
	hint := strings.TrimSpace(item.ActionHint)
	key := strings.TrimSpace(item.ActionKey)
	if hint != "" && key != "" {
		return label + " " + hint + " (" + key + ")"
	}
	if hint != "" {
		return label + " " + hint
	}
	if key != "" {
		return label + " (" + key + ")"
	}
	return label
}

func detailItemCanTriggerLoad(item DetailItem) bool {
	return item.AutoLoad || strings.TrimSpace(item.ActionLabel) != "" || strings.TrimSpace(item.ActionHint) != "" || strings.TrimSpace(item.ActionKey) != ""
}

func detailLoadingBarText(step int) string {
	const width = 18
	filled := step % (width + 1)
	if filled < 0 {
		filled = 0
	}
	return "[" + strings.Repeat("=", filled) + strings.Repeat(" ", width-filled) + "] Loading FASTA..."
}

func sanitizeDetailTabTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "Details"
	}
	return title
}

func fitTextRunes(text string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func wrapDetailValueLines(value string, width int) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return []string{"~"}
	}
	if width <= 0 {
		return []string{value}
	}
	parts := strings.Split(value, "\n")
	lines := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimRight(part, "\r")
		if part == "" {
			lines = append(lines, "")
			continue
		}
		runes := []rune(part)
		for len(runes) > width {
			lines = append(lines, string(runes[:width]))
			runes = runes[width:]
		}
		lines = append(lines, string(runes))
	}
	if len(lines) == 0 {
		return []string{"~"}
	}
	return lines
}

func wrapPlainText(text string, width int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{""}
	}
	if width <= 0 {
		return []string{text}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}
	lines := make([]string, 0, len(words))
	current := ""
	for _, word := range words {
		if current == "" {
			current = word
			continue
		}
		if len([]rune(current))+1+len([]rune(word)) <= width {
			current += " " + word
			continue
		}
		lines = append(lines, current)
		current = word
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func modalFramePage(breadcrumb string, path []string, title string) InfoPage {
	return InfoPage{
		Breadcrumb: breadcrumb,
		Path:       path,
		Title:      title,
	}
}

func newDetailTabBar(titles []string, current int, onSelect func(index int)) *detailTabBarPrimitive {
	return &detailTabBarPrimitive{
		Box:      tview.NewBox(),
		titles:   append([]string(nil), titles...),
		current:  current,
		onSelect: onSelect,
	}
}

func (d *detailTabBarPrimitive) SetCurrent(index int) {
	if len(d.titles) == 0 {
		d.current = 0
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(d.titles) {
		index = len(d.titles) - 1
	}
	d.current = index
}

func (d *detailTabBarPrimitive) tabPositions(width int) []detailTabPosition {
	positions := make([]detailTabPosition, 0, len(d.titles))
	total := 0
	widths := make([]int, len(d.titles))
	for i, title := range d.titles {
		label := "[ " + sanitizeDetailTabTitle(title) + " ]"
		w := len([]rune(label))
		widths[i] = w
		total += w
		if i > 0 {
			total++
		}
	}
	x := maxInt(0, width-total)
	for i := range d.titles {
		if i > 0 {
			x++
		}
		positions = append(positions, detailTabPosition{index: i, left: x, right: x + widths[i]})
		x += widths[i]
	}
	return positions
}

func (d *detailTabBarPrimitive) Draw(screen tcell.Screen) {
	d.Box.DrawForSubclass(screen, d)
	x, y, width, height := d.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	baseStyle := tcell.StyleDefault.Foreground(tview.Styles.SecondaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor)
	activeStyle := tcell.StyleDefault.Foreground(colorActionText).Background(colorAction).Bold(true)
	for _, pos := range d.tabPositions(width) {
		if pos.left >= width {
			break
		}
		label := fitTextRunes("[ "+sanitizeDetailTabTitle(d.titles[pos.index])+" ]", maxInt(1, width-pos.left))
		style := baseStyle
		if pos.index == d.current {
			style = activeStyle
		}
		printStyledText(screen, x+pos.left, y, width-pos.left, style, label)
	}
}

func (d *detailTabBarPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return d.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if action != tview.MouseLeftClick || event == nil {
			return false, nil
		}
		x, y := event.Position()
		ix, iy, width, height := d.GetInnerRect()
		if height <= 0 || y != iy || x < ix || x >= ix+width {
			return false, nil
		}
		relX := x - ix
		for _, pos := range d.tabPositions(width) {
			if relX >= pos.left && relX < pos.right {
				if d.onSelect != nil {
					d.onSelect(pos.index)
				}
				return true, d
			}
		}
		return false, nil
	})
}

func newDetailListPrimitive(items []DetailItem, current int, changed func(index int)) *detailListPrimitive {
	list := &detailListPrimitive{
		Box:     tview.NewBox(),
		items:   append([]DetailItem(nil), items...),
		current: current,
		follow:  true,
		changed: changed,
	}
	if len(list.items) == 0 {
		list.items = []DetailItem{{Label: "item", Value: "~"}}
	}
	if list.current < 0 {
		list.current = 0
	}
	if list.current >= len(list.items) {
		list.current = len(list.items) - 1
	}
	return list
}

func (d *detailListPrimitive) SetItems(items []DetailItem) {
	d.items = append([]DetailItem(nil), items...)
	if len(d.items) == 0 {
		d.items = []DetailItem{{Label: "item", Value: "~"}}
	}
	if d.current >= len(d.items) {
		d.current = len(d.items) - 1
	}
	if d.current < 0 {
		d.current = 0
	}
	d.offset = 0
	d.follow = true
}

func (d *detailListPrimitive) SetCurrent(index int) {
	if len(d.items) == 0 {
		d.current = 0
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(d.items) {
		index = len(d.items) - 1
	}
	if d.current == index {
		return
	}
	d.current = index
	d.follow = true
	if d.changed != nil {
		d.changed(index)
	}
}

func (d *detailListPrimitive) Move(delta int) {
	if len(d.items) == 0 || delta == 0 {
		return
	}
	d.SetCurrent(d.current + delta)
}

func (d *detailListPrimitive) CurrentItem() DetailItem {
	if len(d.items) == 0 {
		return DetailItem{}
	}
	if d.current < 0 || d.current >= len(d.items) {
		return d.items[0]
	}
	return d.items[d.current]
}

func (d *detailListPrimitive) CurrentIndex() int {
	return d.current
}

func (d *detailListPrimitive) renderedLines(width int) []detailRenderedLine {
	lines := make([]detailRenderedLine, 0, len(d.items)*2)
	labelWidth := maxInt(8, minInt(24, width/3))
	valueWidth := width - labelWidth - 4
	if valueWidth < 8 {
		valueWidth = maxInt(1, width-4)
	}
	for i, item := range d.items {
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = fmt.Sprintf("item %d", i+1)
		}
		lines = append(lines, detailRenderedLine{itemIndex: i, text: fitTextRunes(label+":", maxInt(1, labelWidth)), label: true})
		if item.Loading {
			lines = append(lines, detailRenderedLine{itemIndex: i, text: "[Loading...]", label: false})
		}
		for _, line := range wrapDetailValueLines(item.Value, valueWidth) {
			lines = append(lines, detailRenderedLine{itemIndex: i, text: line})
		}
		if actionText := detailItemActionText(item); actionText != "" {
			lines = append(lines, detailRenderedLine{itemIndex: i, text: actionText})
		}
		if i < len(d.items)-1 {
			lines = append(lines, detailRenderedLine{itemIndex: i, text: ""})
		}
	}
	return lines
}

func (d *detailListPrimitive) itemBounds(lines []detailRenderedLine) [][2]int {
	bounds := make([][2]int, len(d.items))
	for i := range bounds {
		bounds[i] = [2]int{-1, -1}
	}
	for lineIndex, line := range lines {
		if bounds[line.itemIndex][0] == -1 {
			bounds[line.itemIndex][0] = lineIndex
		}
		bounds[line.itemIndex][1] = lineIndex
	}
	return bounds
}

func (d *detailListPrimitive) ensureItemVisible(width int, height int) {
	if height <= 0 || len(d.items) == 0 {
		return
	}
	lines := d.renderedLines(maxInt(1, width))
	bounds := d.itemBounds(lines)
	if d.current < 0 || d.current >= len(bounds) {
		return
	}
	start := bounds[d.current][0]
	end := bounds[d.current][1]
	if start < 0 {
		return
	}
	if d.offset > start {
		d.offset = start
	}
	if end >= d.offset+height {
		d.offset = end - height + 1
	}
	if d.offset < 0 {
		d.offset = 0
	}
	maxOffset := maxInt(0, len(lines)-height)
	if d.offset > maxOffset {
		d.offset = maxOffset
	}
}

func (d *detailListPrimitive) clampOffset(width int, height int) {
	if height <= 0 {
		d.offset = 0
		return
	}
	lines := d.renderedLines(maxInt(1, width))
	maxOffset := maxInt(0, len(lines)-height)
	if d.offset < 0 {
		d.offset = 0
	}
	if d.offset > maxOffset {
		d.offset = maxOffset
	}
}

func (d *detailListPrimitive) Scroll(delta int, width int, height int) {
	if delta == 0 {
		return
	}
	d.offset += delta
	d.clampOffset(width, height)
	d.follow = false
}

func (d *detailListPrimitive) Draw(screen tcell.Screen) {
	d.Box.DrawForSubclass(screen, d)
	x, y, width, height := d.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	lines := d.renderedLines(width)
	if d.follow {
		d.ensureItemVisible(width, height)
	} else {
		d.clampOffset(width, height)
	}
	baseStyle := tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor)
	labelStyle := tcell.StyleDefault.Foreground(tview.Styles.SecondaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor).Bold(true)
	activeStyle := tcell.StyleDefault.Foreground(colorActionText).Background(colorAction)
	activeLabelStyle := tcell.StyleDefault.Foreground(colorActionText).Background(colorAction).Bold(true)
	for row := 0; row < height; row++ {
		lineIndex := d.offset + row
		if lineIndex >= len(lines) {
			break
		}
		line := lines[lineIndex]
		style := baseStyle
		if line.label {
			style = labelStyle
		}
		if line.itemIndex == d.current {
			if line.label {
				style = activeLabelStyle
			} else {
				style = activeStyle
			}
		}
		printStyledText(screen, x, y+row, width, style, fitTextRunes(line.text, width))
	}
}

func (d *detailListPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return d.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if event == nil {
			return false, nil
		}
		x, y := event.Position()
		ix, iy, width, height := d.GetInnerRect()
		if x < ix || x >= ix+width || y < iy || y >= iy+height {
			return false, nil
		}
		switch action {
		case tview.MouseLeftClick:
			lines := d.renderedLines(width)
			lineIndex := d.offset + (y - iy)
			if lineIndex >= 0 && lineIndex < len(lines) {
				d.SetCurrent(lines[lineIndex].itemIndex)
			}
			return true, d
		case tview.MouseScrollUp:
			d.Scroll(-3, width, height)
			return true, d
		case tview.MouseScrollDown:
			d.Scroll(3, width, height)
			return true, d
		default:
			return false, nil
		}
	})
}

func newDetailOverlay(app *tview.Application, title string, pages []DetailPage, onCopy func() error, load func(ctx context.Context, pageIndex int, itemIndex int) (DetailItem, bool, error), extra func(pageIndex int, itemIndex int), close func()) *detailOverlay {
	ctx, cancel := context.WithCancel(context.Background())
	overlay := &detailOverlay{pages: append([]DetailPage(nil), pages...), load: load, extra: extra, app: app, ctx: ctx, cancel: cancel}
	titles := make([]string, 0, len(overlay.pages))
	for _, page := range overlay.pages {
		titles = append(titles, sanitizeDetailTabTitle(page.Title))
	}
	overlay.body = newButtonFlex()
	overlay.body.SetBorder(true)
	overlay.body.SetTitle(" " + trimColon(title) + " ")
	overlay.body.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(overlay.body.Box, true)
	attachFocusBorder(overlay.body.Box)
	overlay.tabs = newDetailTabBar(titles, 0, func(index int) {
		overlay.SetPage(index)
	})
	overlay.list = newDetailListPrimitive(nil, 0, nil)
	overlay.body.AddItem(overlay.tabs, 1, 0, false)
	overlay.body.AddItem(overlay.list, 0, 1, true)
	overlay.buttons = buttonRow(
		buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: func() { overlay.Close(); close() }, Visible: true},
		buttonSpec{Label: ButtonCopy, Shortcut: ShortcutCopy, Action: func() { _ = onCopy() }, Visible: true},
		buttonSpec{Label: ButtonRunBLAST, Shortcut: ShortcutBlast, Action: func() {
			if overlay.extra == nil {
				return
			}
			pageIndex, itemIndex := overlay.CurrentIndexes()
			overlay.extra(pageIndex, itemIndex)
		}, Visible: false, Primary: true},
	)
	addButtonRow(overlay.body, overlay.buttons)
	addHints(overlay.body, []string{"Up/Down chooses items. Mouse wheel or touchpad scroll moves the page content. Left/Right or Tab switches pages. FASTA starts loading automatically when its page opens. Enter reloads the selected loadable item. Ctrl+Y copies the selected item."})
	overlay.SetPage(0)
	return overlay
}

// Close stops spinner/result workers before the overlay is removed. It is
// safe to call from either a UI callback or a navigation handler.
func (d *detailOverlay) Close() {
	if d == nil || !d.closed.CompareAndSwap(false, true) {
		return
	}
	d.cancel()
}

func (d *detailOverlay) SetPage(index int) {
	if len(d.pages) == 0 {
		d.current = 0
		d.tabs.SetCurrent(0)
		d.list.SetItems([]DetailItem{{Label: "details", Value: "~"}})
		return
	}
	if index < 0 {
		index = len(d.pages) - 1
	}
	if index >= len(d.pages) {
		index = 0
	}
	d.current = index
	d.tabs.SetCurrent(index)
	d.list.SetItems(d.pages[index].Items)
	if d.buttons != nil && len(d.buttons.buttons) >= 3 {
		isFastaPage := strings.EqualFold(strings.TrimSpace(d.pages[index].Title), "FASTA")
		d.buttons.buttons[2].Visible = isFastaPage && d.extra != nil
	}
	d.autoLoadCurrentPage()
}

func (d *detailOverlay) MovePage(delta int) {
	if len(d.pages) == 0 {
		return
	}
	d.SetPage(d.current + delta)
}

func (d *detailOverlay) CurrentItem() DetailItem {
	return d.list.CurrentItem()
}

func (d *detailOverlay) CurrentIndexes() (int, int) {
	return d.current, d.list.CurrentIndex()
}

func (d *detailOverlay) TriggerCurrentLoad() (bool, error) {
	if d == nil || d.closed.Load() {
		return false, context.Canceled
	}
	if d.load == nil {
		return false, nil
	}
	pageIndex, itemIndex := d.CurrentIndexes()
	if pageIndex < 0 || pageIndex >= len(d.pages) {
		return false, nil
	}
	if itemIndex < 0 || itemIndex >= len(d.pages[pageIndex].Items) {
		return false, nil
	}
	item := d.pages[pageIndex].Items[itemIndex]
	if !detailItemNeedsLoad(item) {
		return false, nil
	}
	item.Loading = true
	item.Value = detailLoadingBarText(0)
	d.pages[pageIndex].Items[itemIndex] = item
	d.list.SetItems(d.pages[pageIndex].Items)
	if d.app == nil {
		updated, handled, err := d.load(d.ctx, pageIndex, itemIndex)
		if err != nil {
			item.Loading = false
			d.pages[pageIndex].Items[itemIndex] = item
			d.list.SetItems(d.pages[pageIndex].Items)
			return handled, err
		}
		if handled {
			updated.Loading = false
			d.pages[pageIndex].Items[itemIndex] = updated
			d.list.SetItems(d.pages[pageIndex].Items)
		} else {
			item.Loading = false
			d.pages[pageIndex].Items[itemIndex] = item
		}
		return handled, nil
	}
	d.workers.Add(2)
	go func() {
		defer d.workers.Done()
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		done := make(chan struct{})
		var updated DetailItem
		var handled bool
		var loadErr error
		go func() {
			defer d.workers.Done()
			updated, handled, loadErr = d.load(d.ctx, pageIndex, itemIndex)
			close(done)
		}()
		step := 0
	loop:
		for {
			select {
			case <-done:
				break loop
			case <-d.ctx.Done():
				return
			case <-ticker.C:
				step++
				if !d.app.QueueUpdateDrawContext(d.ctx, func() {
					current := d.pages[pageIndex].Items[itemIndex]
					if !current.Loading {
						return
					}
					current.Value = detailLoadingBarText(step)
					d.pages[pageIndex].Items[itemIndex] = current
					if d.current == pageIndex {
						d.list.SetItems(d.pages[pageIndex].Items)
					}
				}) {
					return
				}
			}
		}
		if !d.app.QueueUpdateDrawContext(d.ctx, func() {
			if loadErr != nil {
				current := d.pages[pageIndex].Items[itemIndex]
				current.Loading = false
				current.Value = "Load failed: " + loadErr.Error()
				current.ActionLabel = ""
				current.ActionHint = ""
				current.ActionKey = ""
				d.pages[pageIndex].Items[itemIndex] = current
			} else if handled {
				updated.Loading = false
				d.pages[pageIndex].Items[itemIndex] = updated
			} else {
				item.Loading = false
				d.pages[pageIndex].Items[itemIndex] = item
			}
			if d.current == pageIndex {
				d.list.SetItems(d.pages[pageIndex].Items)
			}
		}) {
			return
		}
	}()
	return true, nil
}

func (d *detailOverlay) autoLoadCurrentPage() {
	if d.load == nil || d.current < 0 || d.current >= len(d.pages) {
		return
	}
	for itemIndex, item := range d.pages[d.current].Items {
		if detailItemNeedsLoad(item) {
			d.list.SetCurrent(itemIndex)
			_, _ = d.TriggerCurrentLoad()
			return
		}
	}
}

func detailItemNeedsLoad(item DetailItem) bool {
	return detailItemCanTriggerLoad(item)
}

func (d *detailOverlay) Body() tview.Primitive {
	return d.body
}

func newLocalizedHelpModal(app *tview.Application, pages []localizedHelpPage, close func()) *localizedHelpModal {
	modal := &localizedHelpModal{pages: normalizeLocalizedHelpPages(pages)}
	modal.index = int(helpLanguageIndex.Load())
	if modal.index < 0 || modal.index >= len(modal.pages) {
		modal.index = 0
	}
	modal.helpBody = newButtonFlex()
	modal.helpBody.SetBorder(true)
	modal.helpBody.SetTitle(" Help ")
	modal.helpBody.SetTitleAlign(tview.AlignCenter)
	modal.helpTitle = textBlock("")
	modal.helpTitle.SetTextAlign(tview.AlignCenter)
	modal.helpTitle.SetTextColor(tview.Styles.SecondaryTextColor)
	modal.helpBody.AddItem(modal.helpTitle, 1, 0, false)
	modal.helpText = textBlock("")
	modal.helpText.SetScrollable(true)
	modal.helpText.SetBorder(true)
	modal.helpBody.AddItem(modal.helpText, 0, 1, true)
	languageButtons := make([]buttonSpec, 0, len(modal.pages)+1)
	for i := range modal.pages {
		index := i
		page := modal.pages[i]
		languageButtons = append(languageButtons, buttonSpec{
			Label:    page.Label,
			Shortcut: page.Shortcut,
			Action: func() {
				modal.SetLanguage(app, index)
			},
			Visible: true,
		})
	}
	languageButtons = append(languageButtons,
		buttonSpec{Label: ButtonClose, Shortcut: ShortcutBack, Action: close, Visible: true},
	)
	modal.helpButtons = buttonRow(languageButtons...)
	addButtonRow(modal.helpBody, modal.helpButtons)
	addHints(modal.helpBody, []string{"1/2/3 switch English, 中文, and 日本語. Up/Down scroll. PageUp/PageDown scroll faster. Esc or F1 closes help."})
	modal.SetLanguage(app, modal.index)
	return modal
}

func normalizeLocalizedHelpPages(pages []localizedHelpPage) []localizedHelpPage {
	out := append([]localizedHelpPage(nil), pages...)
	defaults := []localizedHelpPage{
		{Label: "English", Shortcut: "1", Title: "Help", Text: "No help text is available."},
		{Label: "中文", Shortcut: "2", Title: "帮助", Text: "没有可用的帮助内容。"},
		{Label: "日本語", Shortcut: "3", Title: "ヘルプ", Text: "利用できるヘルプはありません。"},
	}
	for len(out) < len(defaults) {
		out = append(out, defaults[len(out)])
	}
	for i := range defaults {
		if strings.TrimSpace(out[i].Label) == "" {
			out[i].Label = defaults[i].Label
		}
		if strings.TrimSpace(out[i].Shortcut) == "" {
			out[i].Shortcut = defaults[i].Shortcut
		}
		if strings.TrimSpace(out[i].Title) == "" {
			out[i].Title = defaults[i].Title
		}
		if strings.TrimSpace(out[i].Text) == "" {
			out[i].Text = defaults[i].Text
		}
	}
	return out[:len(defaults)]
}

func (m *localizedHelpModal) SetLanguage(app *tview.Application, index int) {
	if m == nil || len(m.pages) == 0 {
		return
	}
	if index < 0 {
		index = len(m.pages) - 1
	}
	if index >= len(m.pages) {
		index = 0
	}
	m.index = index
	helpLanguageIndex.Store(int32(index))
	active := m.pages[m.index]
	if m.helpTitle != nil {
		m.helpTitle.SetText(active.Title)
	}
	if m.helpText != nil {
		m.helpText.SetText(active.Text)
		m.helpText.ScrollToBeginning()
	}
	if app != nil && m.helpText != nil {
		app.SetFocus(m.helpText)
	}
}

func (m *localizedHelpModal) Body() tview.Primitive {
	if m == nil {
		return nil
	}
	return m.helpBody
}

func (m *localizedHelpModal) Title() string {
	if m == nil || len(m.pages) == 0 {
		return "Help"
	}
	return m.pages[m.index].Title
}

func (m *localizedHelpModal) TextView() *tview.TextView {
	if m == nil {
		return nil
	}
	return m.helpText
}

func (m *localizedHelpModal) HandleKey(app *tview.Application, event *tcell.EventKey, close func()) bool {
	if m == nil || event == nil {
		return false
	}
	switch {
	case event.Key() == tcell.KeyEscape || shortcutMatchesEvent(ShortcutHelp, event):
		if close != nil {
			close()
		}
		return true
	case shortcutMatchesEvent("1", event):
		m.SetLanguage(app, 0)
		return true
	case shortcutMatchesEvent("2", event):
		m.SetLanguage(app, 1)
		return true
	case shortcutMatchesEvent("3", event):
		m.SetLanguage(app, 2)
		return true
	case event.Key() == tcell.KeyUp:
		scrollTextView(m.helpText, -1)
		return true
	case event.Key() == tcell.KeyDown:
		scrollTextView(m.helpText, 1)
		return true
	case event.Key() == tcell.KeyPgUp:
		scrollTextView(m.helpText, -10)
		return true
	case event.Key() == tcell.KeyPgDn:
		scrollTextView(m.helpText, 10)
		return true
	}
	return false
}

func scrollTextView(view *tview.TextView, delta int) {
	if view == nil || delta == 0 {
		return
	}
	row, column := view.GetScrollOffset()
	row += delta
	if row < 0 {
		row = 0
	}
	view.ScrollTo(row, column)
}

func isCopyShortcut(event *tcell.EventKey) bool {
	return shortcutMatchesEvent(ShortcutCopy, event)
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func modalHeightForContent(contentRows int, minHeight int, maxHeight int) int {
	height := contentRows
	if height < minHeight {
		height = minHeight
	}
	if maxHeight > 0 && height > maxHeight {
		height = maxHeight
	}
	return height
}

func externalReferenceInterProRows() int {
	const (
		outerBorderRows = 2
		checkboxRows    = 1
		paramsRows      = 7
	)
	return outerBorderRows + checkboxRows + paramsRows
}

func externalReferenceMotifRows() int {
	const (
		borderRows      = 2
		checkboxRows    = 1
		descriptionRows = 2
		inputRows       = 1
	)
	return borderRows + checkboxRows + descriptionRows + inputRows
}

func externalReferenceModalHeight(messageRows int) int {
	const (
		modalBorderRows = 2
		autoLabelRows   = 3
		uniProtRows     = 3
		buttonRows      = 1
		hintRows        = 2
	)
	contentRows := modalBorderRows + messageRows + autoLabelRows + uniProtRows +
		externalReferenceInterProRows() + externalReferenceMotifRows() + buttonRows + hintRows
	return modalHeightForContent(contentRows, contentRows, 70)
}

func rowSelectionFirstSortableColumn(columns []TableColumn) int {
	for i, column := range columns {
		if column.Sortable {
			return i
		}
	}
	return -1
}

func rowSelectionSortArrow(direction SortDirection) string {
	if direction == SortDescending {
		return " v"
	}
	return " ^"
}

var numericTableValuePattern = regexp.MustCompile(`^\s*-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\s*$`)

func compareTableValues(left, right string) int {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if numericTableValuePattern.MatchString(left) && numericTableValuePattern.MatchString(right) {
		leftNumber, leftErr := strconv.ParseFloat(left, 64)
		rightNumber, rightErr := strconv.ParseFloat(right, 64)
		if leftErr == nil && rightErr == nil {
			switch {
			case leftNumber < rightNumber:
				return -1
			case leftNumber > rightNumber:
				return 1
			default:
				return 0
			}
		}
	}
	return strings.Compare(strings.ToLower(left), strings.ToLower(right))
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func indentSecondary(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lines := strings.Split(value, "\n")
	for i := range lines {
		lines[i] = "  " + strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

func defaultChoiceFilter(query string, choices []Choice) []Choice {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return append([]Choice{}, choices...)
	}
	out := make([]Choice, 0, len(choices))
	for _, choice := range choices {
		haystack := strings.ToLower(choice.Label + " " + choice.Description + " " + choice.Value)
		if strings.Contains(haystack, query) {
			out = append(out, choice)
		}
	}
	return out
}

func searchResultOffsetForSelection(currentOffset int, selectedIndex int, visibleCount int, viewportHeight int) int {
	if visibleCount <= 0 || viewportHeight <= 0 {
		return 0
	}
	totalRows := visibleCount * 2
	maxOffset := totalRows - viewportHeight
	if maxOffset < 0 {
		maxOffset = 0
	}
	offset := currentOffset
	if offset < 0 {
		offset = 0
	}
	if offset > maxOffset {
		offset = maxOffset
	}
	selectedTop := selectedIndex * 2
	selectedBottom := selectedTop + 1
	if selectedTop < offset {
		offset = selectedTop
	} else if selectedBottom >= offset+viewportHeight {
		offset = selectedBottom - viewportHeight + 1
	}
	if offset < 0 {
		return 0
	}
	if offset > maxOffset {
		return maxOffset
	}
	return offset
}

func textBlock(text string) *tview.TextView {
	return tview.NewTextView().
		SetText(strings.TrimSpace(text)).
		SetTextColor(tview.Styles.PrimaryTextColor).
		SetDynamicColors(true).
		SetWrap(true)
}

func textPanel(title string, text string) *tview.TextView {
	view := textBlock(text)
	view.SetBorder(true)
	view.SetTitle(" " + trimColon(title) + " ")
	view.SetTitleAlign(tview.AlignCenter)
	setFocusBorder(view.Box, true)
	attachFocusBorder(view.Box)
	return view
}

func sectionHeader(title string) *tview.TextView {
	title = strings.TrimSpace(trimColon(title))
	if title == "" {
		title = "Section"
	}
	return tview.NewTextView().
		SetText("[gray]-- " + title + " " + strings.Repeat("-", 48)).
		SetTextColor(tview.Styles.SecondaryTextColor).
		SetDynamicColors(true).
		SetWrap(false)
}

func centeredPrimitive(primitive tview.Primitive, width int, height int) tview.Primitive {
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 16
	}
	return tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(nil, 0, 1, false).
			AddItem(primitive, height, 0, true).
			AddItem(nil, 0, 1, false), width, 0, true).
		AddItem(nil, 0, 1, false)
}

type flexAdder interface {
	AddItem(tview.Primitive, int, int, bool) *tview.Flex
}

func addHints(body flexAdder, hints []string) {
	lines := make([]string, 0, len(hints))
	for _, hint := range hints {
		hint = strings.TrimSpace(hint)
		if hint == "" {
			continue
		}
		lines = append(lines, hint)
	}
	if len(lines) > 0 {
		body.AddItem(hintView(strings.Join(lines, " | ")), 1, 0, false)
	}
}

func navButtons(allowBack bool, allowHome bool, allowConfirm bool, confirmText string, nav func(NavAction), confirm func()) *buttonRowPrimitive {
	return navButtonsWithShortcut(allowBack, allowHome, allowConfirm, confirmText, "Enter", nav, confirm)
}

func navButtonsWithShortcut(allowBack bool, allowHome bool, allowConfirm bool, confirmText string, confirmShortcut string, nav func(NavAction), confirm func()) *buttonRowPrimitive {
	buttons := []buttonSpec{
		{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { nav(NavBack) }, Visible: allowBack},
		{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { nav(NavHome) }, Visible: allowHome},
		{Label: conciseActionLabel(confirmText, ButtonSelect), Shortcut: confirmShortcut, Action: confirm, Visible: allowConfirm, Primary: true},
	}
	return buttonRow(buttons...)
}

func modalButtons(actions []buttonSpec, allowConfirm bool, confirmText string, confirmShortcut string, nav func(NavAction), confirm func()) *buttonRowPrimitive {
	buttons := make([]buttonSpec, 0, len(actions)+2)
	hasCloseAction := false
	if nav != nil {
		buttons = append(buttons, buttonSpec{
			Label:    ButtonClose,
			Shortcut: ShortcutBack,
			Action:   func() { nav(NavBack) },
			Visible:  true,
		})
	}
	for _, action := range actions {
		if actionLooksLikeClose(action.Label, "") {
			hasCloseAction = true
		}
		if action.Visible && strings.EqualFold(strings.TrimSpace(action.Shortcut), ShortcutBack) && actionLooksLikeClose(action.Label, "") && len(buttons) > 0 && buttons[0].Label == ButtonClose {
			buttons = buttons[1:]
		}
		action.Primary = false
		buttons = append(buttons, action)
	}
	if !hasCloseAction && nav != nil && len(buttons) > 0 && buttons[0].Label != ButtonClose {
		buttons = append([]buttonSpec{{
			Label:    ButtonClose,
			Shortcut: ShortcutBack,
			Action:   func() { nav(NavBack) },
			Visible:  true,
		}}, buttons...)
	}
	buttons = append(buttons, buttonSpec{
		Label:    conciseActionLabel(confirmText, ButtonOK),
		Shortcut: confirmShortcut,
		Action:   confirm,
		Visible:  allowConfirm,
		Primary:  true,
	})
	return buttonRow(buttons...)
}

func closeOnlyModalButtons(actions []buttonSpec, allowConfirm bool, confirmText string, confirmShortcut string, close func(), confirm func()) *buttonRowPrimitive {
	buttons := []buttonSpec{{
		Label:    ButtonClose,
		Shortcut: ShortcutBack,
		Action:   close,
		Visible:  true,
	}}
	for _, action := range actions {
		if action.Visible && actionLooksLikeClose(action.Label, "") && strings.EqualFold(strings.TrimSpace(action.Shortcut), ShortcutBack) {
			continue
		}
		action.Primary = false
		buttons = append(buttons, action)
	}
	buttons = append(buttons, buttonSpec{
		Label:    conciseActionLabel(confirmText, ButtonOK),
		Shortcut: confirmShortcut,
		Action:   confirm,
		Visible:  allowConfirm,
		Primary:  true,
	})
	return buttonRow(buttons...)
}

func inputButtons(allowBack bool, allowHome bool, confirmText string, confirmShortcut string, paste func(), nav func(NavAction), confirm func()) *buttonRowPrimitive {
	buttons := []buttonSpec{
		{Label: ButtonBack, Shortcut: ShortcutBack, Action: func() { nav(NavBack) }, Visible: allowBack},
		{Label: ButtonHome, Shortcut: ShortcutHome, Action: func() { nav(NavHome) }, Visible: allowHome},
		{Label: ButtonPaste, Shortcut: ShortcutPaste, Action: paste, Visible: paste != nil},
		{Label: conciseActionLabel(confirmText, ButtonApply), Shortcut: confirmShortcut, Action: confirm, Visible: true, Primary: true},
	}
	return buttonRow(buttons...)
}

func clipPrimitive(child tview.Primitive) *clippedPrimitive {
	return &clippedPrimitive{Box: tview.NewBox(), child: child}
}

func (c *clippedPrimitive) Draw(screen tcell.Screen) {
	if c == nil || c.child == nil {
		return
	}
	x, y, width, height := c.GetRect()
	if width <= 0 || height <= 0 {
		return
	}
	screenWidth, screenHeight := screen.Size()
	if screenWidth <= 0 || screenHeight <= 0 || x >= screenWidth || y >= screenHeight {
		return
	}
	if width > screenWidth-x {
		width = screenWidth - x
	}
	if height > screenHeight-y {
		height = screenHeight - y
	}
	c.child.SetRect(x, y, width, height)
	c.child.Draw(&clippingScreen{Screen: screen, x: x, y: y, width: width, height: height})
}

func (c *clippedPrimitive) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return c.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if c.child == nil {
			return
		}
		if handler := c.child.InputHandler(); handler != nil {
			handler(event, setFocus)
		}
	})
}

func (c *clippedPrimitive) Focus(delegate func(p tview.Primitive)) {
	if c.child != nil {
		delegate(c.child)
		return
	}
	c.Box.Focus(delegate)
}

func (c *clippedPrimitive) HasFocus() bool {
	if c.child != nil && c.child.HasFocus() {
		return true
	}
	return c.Box.HasFocus()
}

func (c *clippedPrimitive) Blur() {
	c.Box.Blur()
	if c.child != nil {
		c.child.Blur()
	}
}

func (c *clippedPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return c.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if c.child == nil || event == nil {
			return false, nil
		}
		mouseX, mouseY := event.Position()
		if !primitiveContains(c.child, mouseX, mouseY) {
			return false, nil
		}
		if handler := c.child.MouseHandler(); handler != nil {
			return handler(action, event, setFocus)
		}
		return false, nil
	})
}

func (c *clippedPrimitive) PasteHandler() func(text string, setFocus func(p tview.Primitive)) {
	return c.WrapPasteHandler(func(text string, setFocus func(p tview.Primitive)) {
		if c.child == nil {
			return
		}
		if handler := c.child.PasteHandler(); handler != nil {
			handler(text, setFocus)
		}
	})
}

func (p *focusProxyPrimitive) Draw(screen tcell.Screen) {
	p.Box.DrawForSubclass(screen, p)
	if p.child == nil {
		return
	}
	x, y, width, height := p.GetInnerRect()
	p.child.SetRect(x, y, width, height)
	p.child.Draw(screen)
}

func (p *focusProxyPrimitive) InputHandler() func(event *tcell.EventKey, setFocus func(pr tview.Primitive)) {
	return p.WrapInputHandler(func(event *tcell.EventKey, setFocus func(pr tview.Primitive)) {
		if p.child == nil {
			return
		}
		if handler := p.child.InputHandler(); handler != nil {
			handler(event, setFocus)
		}
	})
}

func (p *focusProxyPrimitive) Focus(delegate func(pr tview.Primitive)) {
	if p.focusTarget != nil {
		if target := p.focusTarget(); target != nil {
			delegate(target)
			return
		}
	}
	if p.child != nil {
		delegate(p.child)
		return
	}
	p.Box.Focus(delegate)
}

func (p *focusProxyPrimitive) HasFocus() bool {
	if p.child != nil && p.child.HasFocus() {
		return true
	}
	return p.Box.HasFocus()
}

func (p *focusProxyPrimitive) Blur() {
	p.Box.Blur()
	if p.child != nil {
		p.child.Blur()
	}
}

func (p *focusProxyPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(pr tview.Primitive)) (bool, tview.Primitive) {
	return p.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(pr tview.Primitive)) (bool, tview.Primitive) {
		if p.child == nil || event == nil {
			return false, nil
		}
		mouseX, mouseY := event.Position()
		if !primitiveContains(p.child, mouseX, mouseY) {
			return false, nil
		}
		if handler := p.child.MouseHandler(); handler != nil {
			return handler(action, event, setFocus)
		}
		return false, nil
	})
}

func (p *focusProxyPrimitive) PasteHandler() func(text string, setFocus func(pr tview.Primitive)) {
	return p.WrapPasteHandler(func(text string, setFocus func(pr tview.Primitive)) {
		if p.child == nil {
			return
		}
		if handler := p.child.PasteHandler(); handler != nil {
			handler(text, setFocus)
		}
	})
}

func primitiveContains(primitive tview.Primitive, x int, y int) bool {
	rectX, rectY, width, height := primitive.GetRect()
	return x >= rectX && x < rectX+width && y >= rectY && y < rectY+height
}

func primitiveBox(primitive tview.Primitive) *tview.Box {
	switch p := primitive.(type) {
	case *tview.InputField:
		return p.Box
	case *tview.Checkbox:
		return p.Box
	case *checkboxModule:
		return p.Box
	case *tview.TextArea:
		return p.Box
	case *tview.TextView:
		return p.Box
	case *tview.Table:
		return p.Box
	case *tview.List:
		return p.Box
	case *tview.DropDown:
		return p.Box
	case *clippedPrimitive:
		return primitiveBox(p.child)
	case *buttonFlex:
		return p.Box
	case *buttonRowPrimitive:
		return p.Box
	}
	return nil
}

func inputFieldEditKey(event *tcell.EventKey) bool {
	if event == nil {
		return false
	}
	switch event.Key() {
	case tcell.KeyRune, tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyDelete,
		tcell.KeyCtrlD, tcell.KeyCtrlK, tcell.KeyCtrlU, tcell.KeyCtrlW,
		tcell.KeyLeft, tcell.KeyRight, tcell.KeyHome, tcell.KeyEnd:
		return true
	default:
		return false
	}
}

func deliverInputFieldKey(input *tview.InputField, event *tcell.EventKey, app *tview.Application) {
	if input == nil || event == nil {
		return
	}
	if handler := input.InputHandler(); handler != nil {
		handler(event, func(p tview.Primitive) {
			if app != nil && p != nil {
				app.SetFocus(p)
			}
		})
	}
}

func newNameInputField(initial string) *tview.InputField {
	input := tview.NewInputField().
		SetLabel("name ").
		SetText(strings.TrimSpace(initial)).
		SetFieldWidth(renameDialogFieldWidth)
	input.SetFieldTextColor(tview.Styles.PrimaryTextColor)
	input.SetLabelColor(tview.Styles.PrimaryTextColor)
	input.SetFieldBackgroundColor(colorPanel)
	return input
}

func runInputFieldPaste(app *tview.Application, input *tview.InputField, status *pasteStatus) {
	if app == nil || input == nil || status == nil {
		return
	}
	runInlinePaste(app, status, func(text string) {
		if handler := input.PasteHandler(); handler != nil {
			handler(text, func(p tview.Primitive) {
				if p != nil {
					app.SetFocus(p)
				}
			})
		}
	})
}

func buttonRowHandlesShortcut(row *buttonRowPrimitive, event *tcell.EventKey) bool {
	if row == nil || event == nil {
		return false
	}
	for _, button := range row.buttons {
		if !button.Visible || button.Action == nil || strings.TrimSpace(button.Shortcut) == "" {
			continue
		}
		if shortcutMatchesEvent(button.Shortcut, event) {
			button.Action()
			return true
		}
	}
	return false
}

func singleLineInputCapture(app *tview.Application, buttons *buttonRowPrimitive, input *tview.InputField) inputCaptureFunc {
	return func(event *tcell.EventKey) *tcell.EventKey {
		if event == nil {
			return nil
		}
		if buttonRowHandlesShortcut(buttons, event) {
			return nil
		}
		switch event.Key() {
		case tcell.KeyTab, tcell.KeyBacktab:
			return nil
		}
		if inputFieldEditKey(event) {
			deliverInputFieldKey(input, event, app)
			return nil
		}
		return nil
	}
}

func deliverDropDownKey(dropDown *tview.DropDown, event *tcell.EventKey, app *tview.Application) {
	if dropDown == nil || event == nil {
		return
	}
	if handler := dropDown.InputHandler(); handler != nil {
		handler(event, func(p tview.Primitive) {
			if app != nil && p != nil {
				app.SetFocus(p)
			}
		})
	}
}

func (s *clippingScreen) SetContent(x int, y int, mainc rune, combc []rune, style tcell.Style) {
	if x < s.x || x >= s.x+s.width || y < s.y || y >= s.y+s.height {
		return
	}
	s.Screen.SetContent(x, y, mainc, combc, style)
}

func (s *clippingScreen) ShowCursor(x int, y int) {
	if x < s.x || x >= s.x+s.width || y < s.y || y >= s.y+s.height {
		s.Screen.HideCursor()
		return
	}
	s.Screen.ShowCursor(x, y)
}

func newButtonFlex() *buttonFlex {
	return &buttonFlex{Flex: tview.NewFlex().SetDirection(tview.FlexRow)}
}

func (b *buttonFlex) invalidateLayout() {
	if b == nil {
		return
	}
	b.lastLayoutWidth = -1
}

func addButtonRow(body flexAdder, row *buttonRowPrimitive) {
	if body == nil || row == nil {
		return
	}
	body.AddItem(row, 1, 0, true)
	if flex, ok := body.(*buttonFlex); ok {
		flex.rows = append(flex.rows, row)
	}
}

func (b *buttonFlex) Draw(screen tcell.Screen) {
	b.syncButtonRowHeights(screen)
	b.Flex.Draw(screen)
}

func (b *buttonFlex) syncButtonRowHeights(screen tcell.Screen) {
	x, _, width, _ := b.GetInnerRect()
	screenWidth, _ := screen.Size()
	if width <= 0 || screenWidth <= 0 || x >= screenWidth {
		return
	}
	if width > screenWidth-x {
		width = screenWidth - x
	}
	if width == b.lastLayoutWidth {
		return
	}
	b.lastLayoutWidth = width
	for _, row := range b.rows {
		height := row.requiredHeight(width)
		if height < 1 {
			height = 1
		}
		b.ResizeItem(row, height, 0)
	}
}

func (b *buttonRowPrimitive) Draw(screen tcell.Screen) {
	b.Box.DrawForSubclass(screen, b)
	x, y, width, height := b.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	screenWidth, screenHeight := screen.Size()
	if screenWidth <= 0 || screenHeight <= 0 || x >= screenWidth || y >= screenHeight {
		return
	}
	if width > screenWidth-x {
		width = screenWidth - x
	}
	for _, pos := range b.buttonPositions(width) {
		drawY := y + pos.row
		if drawY < 0 || drawY >= screenHeight {
			continue
		}
		style := tcell.StyleDefault.Background(tview.Styles.ContrastBackgroundColor).Foreground(tview.Styles.PrimaryTextColor)
		if pos.button.Primary {
			style = tcell.StyleDefault.Background(colorAction).Foreground(colorActionText).Bold(true)
		}
		if b.HasFocus() && pos.index == b.selected {
			style = tcell.StyleDefault.Background(colorAction).Foreground(colorActionText).Bold(true)
		}
		printStyledText(screen, x+pos.left, drawY, pos.right-pos.left, style, " "+pos.label+" ")
	}
}

func newButtonRow(buttons ...buttonSpec) *buttonRowPrimitive {
	return &buttonRowPrimitive{
		Box:     tview.NewBox(),
		buttons: buttons,
	}
}

func (b *buttonRowPrimitive) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return b.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if event == nil {
			return
		}
		_, _, width, _ := b.GetInnerRect()
		positions := b.buttonPositions(maxInt(1, width))
		if len(positions) == 0 {
			return
		}
		if b.selected < 0 || b.selected >= len(positions) {
			b.selected = 0
		}
		switch event.Key() {
		case tcell.KeyLeft, tcell.KeyUp:
			b.selected = (b.selected - 1 + len(positions)) % len(positions)
			return
		case tcell.KeyRight, tcell.KeyDown:
			b.selected = (b.selected + 1) % len(positions)
			return
		case tcell.KeyRune:
			if event.Rune() == ' ' {
				if action := positions[b.selected].button.Action; action != nil {
					action()
				}
			}
			return
		case tcell.KeyEnter:
		default:
			return
		}
		if button := b.primaryButton(); button != nil && button.Visible && button.Action != nil {
			button.Action()
			return
		}
		for _, button := range b.buttons {
			if button.Visible && button.Action != nil {
				button.Action()
				return
			}
		}
	})
}

func (b *buttonRowPrimitive) setPrimaryLabel(label string) {
	label = conciseActionLabel(label, label)
	if button := b.primaryButton(); button != nil {
		button.Label = label
	}
}

func (b *buttonRowPrimitive) primaryButton() *buttonSpec {
	if b == nil {
		return nil
	}
	for i := range b.buttons {
		if b.buttons[i].Primary && !b.buttons[i].LeftPrimary {
			return &b.buttons[i]
		}
	}
	for i := range b.buttons {
		if b.buttons[i].Primary {
			return &b.buttons[i]
		}
	}
	return nil
}

func canvasEditButtonRow(extras []Action) bool {
	hasCanvasAdd := false
	hasRowAliasSlot := false
	for _, extra := range extras {
		value := strings.TrimSpace(extra.Value)
		if value == "add_item" && extra.ListOnly && strings.EqualFold(strings.TrimSpace(extra.Shortcut), "Ctrl+D") {
			hasCanvasAdd = true
		}
		if value == "rename_row" && extra.TableOnly && strings.EqualFold(strings.TrimSpace(extra.Shortcut), "F2") {
			hasRowAliasSlot = true
		}
	}
	return hasCanvasAdd && hasRowAliasSlot
}

func inputConfirmText(confirmText string, skipWhenEmpty bool, emptyText string, text string) string {
	if skipWhenEmpty && strings.TrimSpace(text) == "" {
		if strings.TrimSpace(emptyText) != "" {
			return emptyText
		}
		return ButtonSkip
	}
	return confirmText
}

func compactButtonLabel(button buttonSpec, rowWidth int) string {
	label := strings.TrimSpace(button.Label)
	shortcut := strings.TrimSpace(button.Shortcut)
	if shortcut == "" {
		return label
	}
	return label + " (" + shortcut + ")"
}

func printStyledText(screen tcell.Screen, x int, y int, maxWidth int, style tcell.Style, text string) {
	screenWidth, screenHeight := screen.Size()
	if screenWidth <= 0 || screenHeight <= 0 || y < 0 || y >= screenHeight || maxWidth <= 0 {
		return
	}
	if x < 0 {
		drop := -x
		runes := []rune(text)
		if drop >= len(runes) {
			return
		}
		text = string(runes[drop:])
		maxWidth -= drop
		x = 0
	}
	if x >= screenWidth {
		return
	}
	if maxWidth > screenWidth-x {
		maxWidth = screenWidth - x
	}
	runes := []rune(text)
	if len(runes) > maxWidth {
		runes = runes[:maxWidth]
	}
	for i, r := range runes {
		screen.SetContent(x+i, y, r, nil, style)
	}
}

func (p *pageSelectorPrimitive) Draw(screen tcell.Screen) {
	p.Box.DrawForSubclass(screen, p)
	x, y, width, height := p.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	screenWidth, screenHeight := screen.Size()
	if screenWidth <= 0 || screenHeight <= 0 || x >= screenWidth || y >= screenHeight {
		return
	}
	if width > screenWidth-x {
		width = screenWidth - x
	}
	if height > screenHeight-y {
		height = screenHeight - y
	}
	style := tcell.StyleDefault.Foreground(tview.Styles.SecondaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor)
	activeStyle := tcell.StyleDefault.Foreground(colorAction).Background(tview.Styles.PrimitiveBackgroundColor).Bold(true)
	total := p.totalPages
	if total < 1 {
		total = 1
	}
	lines := p.pageLines(width, total)
	header := strings.TrimSpace(p.summary)
	if header == "" {
		header = fmt.Sprintf("Page %d/%d | %d matches", p.currentPage+1, total, p.matches)
	}
	printCentered(screen, x, y, width, style, header)
	for i, line := range lines {
		if i+1 >= height {
			break
		}
		lineWidth := len([]rune(line.text))
		left := x + (width-lineWidth)/2
		if left < x {
			left = x
		}
		for _, segment := range line.segments {
			segStyle := style
			if segment.page == p.currentPage {
				segStyle = activeStyle
			}
			printStyledText(screen, left+segment.left, y+i+1, segment.right-segment.left, segStyle, segment.text)
		}
	}
}

func (p *pageSelectorPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if action != tview.MouseLeftClick && action != tview.MouseLeftDown && action != tview.MouseLeftUp {
			return false, nil
		}
		x, y, width, height := p.GetInnerRect()
		mouseX, mouseY := event.Position()
		if mouseX < x || mouseX >= x+width || mouseY < y || mouseY >= y+height {
			return false, nil
		}
		if setFocus != nil {
			setFocus(p)
		}
		if action == tview.MouseLeftDown {
			return true, p
		}
		total := p.totalPages
		if total < 1 {
			total = 1
		}
		lines := p.pageLines(width, total)
		lineIndex := mouseY - y - 1
		if lineIndex >= 0 && lineIndex < len(lines) {
			line := lines[lineIndex]
			lineWidth := len([]rune(line.text))
			left := x + (width-lineWidth)/2
			if left < x {
				left = x
			}
			relativeX := mouseX - left
			for _, segment := range line.segments {
				if relativeX >= segment.left && relativeX < segment.right {
					if p.onSelect != nil && action == tview.MouseLeftClick {
						p.onSelect(segment.page)
					}
					return true, p
				}
			}
		}
		return true, p
	}
}

type pageSelectorLine struct {
	text     string
	segments []pageSelectorSegment
}

type pageSelectorSegment struct {
	page  int
	text  string
	left  int
	right int
}

func (p *pageSelectorPrimitive) pageLines(width int, total int) []pageSelectorLine {
	if width <= 0 {
		width = 80
	}
	lines := []pageSelectorLine{}
	current := pageSelectorLine{}
	appendCurrent := func() {
		if current.text != "" {
			lines = append(lines, current)
			current = pageSelectorLine{}
		}
	}
	for i := 0; i < total; i++ {
		label := fmt.Sprintf(" %d ", i+1)
		if i == p.currentPage {
			label = fmt.Sprintf(" [%d] ", i+1)
		}
		labelWidth := len([]rune(label))
		if current.text != "" && len([]rune(current.text))+labelWidth > width {
			appendCurrent()
		}
		left := len([]rune(current.text))
		current.text += label
		current.segments = append(current.segments, pageSelectorSegment{page: i, text: label, left: left, right: left + labelWidth})
	}
	appendCurrent()
	if len(lines) == 0 {
		lines = append(lines, pageSelectorLine{text: " 1 ", segments: []pageSelectorSegment{{page: 0, text: " 1 ", left: 0, right: 3}}})
	}
	return lines
}

func printCentered(screen tcell.Screen, x int, y int, width int, style tcell.Style, text string) {
	screenWidth, screenHeight := screen.Size()
	if screenWidth <= 0 || screenHeight <= 0 || y < 0 || y >= screenHeight || width <= 0 {
		return
	}
	if x < 0 {
		width += x
		x = 0
	}
	if x >= screenWidth || width <= 0 {
		return
	}
	if width > screenWidth-x {
		width = screenWidth - x
	}
	textWidth := len([]rune(text))
	left := x + (width-textWidth)/2
	if left < x {
		left = x
	}
	printStyledText(screen, left, y, width, style, text)
}

func (b *buttonRowPrimitive) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return b.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if action != tview.MouseLeftClick && action != tview.MouseLeftDown {
			return false, nil
		}
		mouseX, mouseY := event.Position()
		x, y, width, height := b.GetInnerRect()
		if mouseX < x || mouseX >= x+width || mouseY < y || mouseY >= y+height {
			return false, nil
		}
		for _, pos := range b.buttonPositions(width) {
			left := x + pos.left
			right := x + pos.right
			top := y + pos.row
			if mouseY != top || mouseX < left || mouseX >= right {
				continue
			}
			if action == tview.MouseLeftDown {
				return true, b
			}
			b.selected = pos.index
			if setFocus != nil {
				setFocus(b)
			}
			if pos.button.Action != nil {
				pos.button.Action()
			}
			return true, nil
		}
		return false, nil
	})
}

type buttonPosition struct {
	button buttonSpec
	index  int
	label  string
	row    int
	left   int
	right  int
}

func (b *buttonRowPrimitive) visibleButtonGroups() ([]buttonSpec, []buttonSpec) {
	navButtons := []buttonSpec{}
	leftPrimaryButtons := []buttonSpec{}
	primaryButtons := []buttonSpec{}
	for _, button := range b.buttons {
		if !button.Visible {
			continue
		}
		if button.Primary && button.LeftPrimary {
			leftPrimaryButtons = append(leftPrimaryButtons, button)
		} else if button.Primary {
			primaryButtons = append(primaryButtons, button)
		} else {
			navButtons = append(navButtons, button)
		}
	}
	return navButtons, insertPrimaryButtonsFront(primaryButtons, leftPrimaryButtons)
}

func insertPrimaryButtonsFront(buttons []buttonSpec, extras []buttonSpec) []buttonSpec {
	if len(extras) == 0 {
		return append([]buttonSpec(nil), buttons...)
	}
	out := make([]buttonSpec, 0, len(buttons)+len(extras))
	inserted := false
	for _, button := range buttons {
		if button.Primary && !inserted {
			out = append(out, extras...)
			inserted = true
		}
		out = append(out, button)
	}
	if !inserted {
		out = append(out, extras...)
	}
	return out
}

func (b *buttonRowPrimitive) buttonPositions(width int) []buttonPosition {
	if width <= 0 {
		return nil
	}
	positions := []buttonPosition{}
	navButtons, primaryButtons := b.visibleButtonGroups()
	left := 0
	row := 0
	for _, button := range navButtons {
		label := compactButtonLabel(button, width)
		used := buttonWidth(label, width)
		if left > 0 && left+used > width {
			row++
			left = 0
		}
		positions = append(positions, buttonPosition{button: button, label: label, row: row, left: left, right: left + used})
		left += used + 1
	}
	if len(primaryButtons) > 0 {
		primaryRow := 0
		right := width
		if len(navButtons) > 0 {
			primaryRow = row
		}
		for i := len(primaryButtons) - 1; i >= 0; i-- {
			button := primaryButtons[i]
			label := compactButtonLabel(button, width)
			used := buttonWidth(label, width)
			if right < width && right-used < 0 {
				primaryRow++
				right = width
			}
			left := right - used
			if left < 0 {
				left = 0
			}
			if primaryRow == row && overlapsButtonPositions(positions, primaryRow, left, left+used) {
				primaryRow++
				right = width
				left = right - used
				if left < 0 {
					left = 0
				}
			}
			positions = append(positions, buttonPosition{button: button, label: label, row: primaryRow, left: left, right: left + used})
			right = left - 1
		}
	}
	for index := range positions {
		positions[index].index = index
	}
	return positions
}

func overlapsButtonPositions(positions []buttonPosition, row int, left int, right int) bool {
	for _, pos := range positions {
		if pos.row != row {
			continue
		}
		if left < pos.right+1 && right+1 > pos.left {
			return true
		}
	}
	return false
}

func (b *buttonRowPrimitive) requiredHeight(width int) int {
	height := 1
	for _, pos := range b.buttonPositions(width) {
		if pos.row+1 > height {
			height = pos.row + 1
		}
	}
	return height
}

func buttonWidth(label string, rowWidth int) int {
	_ = rowWidth
	used := len([]rune(label)) + 2
	if used < 4 {
		used = 4
	}
	return used
}

type keyBinding struct {
	Key         tcell.Key
	Match       func(*tcell.EventKey) bool
	Action      func()
	ActionEvent func(*tcell.EventKey)
}

func navCapture(app *tview.Application, allowBack bool, allowHome bool, nav func(NavAction), bindings ...keyBinding) func(*tcell.EventKey) *tcell.EventKey {
	_ = app
	return func(event *tcell.EventKey) *tcell.EventKey {
		for _, binding := range bindings {
			matches := false
			if binding.Match != nil {
				matches = binding.Match(event)
			} else {
				matches = event.Key() == binding.Key
			}
			if matches {
				if binding.ActionEvent != nil {
					binding.ActionEvent(event)
				} else if binding.Action != nil {
					binding.Action()
				}
				return nil
			}
		}
		switch event.Key() {
		case tcell.KeyEscape:
			if allowBack {
				nav(NavBack)
				return nil
			}
		case tcell.KeyCtrlO:
			if allowHome {
				nav(NavHome)
				return nil
			}
		}
		return event
	}
}

// isCtrlRun is the canonical primary-action shortcut. Ctrl+R intentionally
// uses the normal rune transport so it works consistently across terminals.
func isCtrlRun(event *tcell.EventKey) bool {
	return shortcutMatchesEvent("Ctrl+R", event)
}

func selectionKey(event *tcell.EventKey) bool {
	if event == nil {
		return false
	}
	if event.Key() == tcell.KeyEnter || event.Key() == tcell.KeyUp || event.Key() == tcell.KeyDown || event.Key() == tcell.KeyPgUp || event.Key() == tcell.KeyPgDn {
		return true
	}
	return event.Key() == tcell.KeyRune && event.Rune() >= '1' && event.Rune() <= '9'
}

func newPasteStatus(focus func()) *pasteStatus {
	return &pasteStatus{
		view:  hintView(""),
		focus: focus,
	}
}

func runInlinePaste(app *tview.Application, status *pasteStatus, insert func(string)) {
	if app == nil || status == nil || insert == nil {
		return
	}
	if !status.busy.CompareAndSwap(false, true) {
		return
	}
	id := status.seq.Add(1)
	status.view.SetTextColor(tview.Styles.SecondaryTextColor)
	status.view.SetText("Reading clipboard...")
	if status.focus != nil {
		status.focus()
	}
	go func() {
		defer status.busy.Store(false)
		text, err := pasteClipboardText()
		if err == nil {
			text, err = sanitizePastedText(text)
		}
		app.QueueUpdateDraw(func() {
			if status.seq.Load() != id {
				return
			}
			if err != nil {
				status.view.SetText("[yellow]Paste failed: " + tview.Escape(err.Error()))
				if status.focus != nil {
					status.focus()
				}
				return
			}
			insert(text)
			status.view.SetText("")
			if status.focus != nil {
				status.focus()
			}
		})
	}()
}

type resolvedInputText struct {
	Text        string
	SourcePath  string
	SourcePaths []string
}

func resolveInputFile(text string) (resolvedInputText, error) {
	text = strings.TrimSpace(text)
	wholePath, wholePathLike, wholeErr := pastedFilePath(text)
	if wholePathLike && wholeErr == nil {
		return resolveInputPath(wholePath)
	}
	paths, multiple, listErr := pastedFilePaths(text)
	if multiple {
		if listErr != nil {
			if wholePathLike && wholeErr != nil {
				return resolvedInputText{}, wholeErr
			}
			return resolvedInputText{}, listErr
		}
		return resolvedInputText{Text: text, SourcePaths: paths}, nil
	}
	if wholePathLike && wholeErr != nil {
		return resolvedInputText{}, wholeErr
	}
	if listErr != nil {
		return resolvedInputText{}, listErr
	}
	return resolvedInputText{Text: text}, nil
}

func resolveOpenedFilePaths(raw bool, paths []string) (resolvedInputText, error) {
	cleaned := make([]string, 0, len(paths))
	for _, candidate := range paths {
		path, ok, err := pastedFilePath(candidate)
		if err != nil {
			return resolvedInputText{}, err
		}
		if !ok {
			return resolvedInputText{}, fmt.Errorf("selected item is not a valid file path: %s", candidate)
		}
		cleaned = append(cleaned, path)
	}
	if len(cleaned) == 0 {
		return resolvedInputText{}, fmt.Errorf("no files were selected")
	}
	if len(cleaned) > 1 {
		return resolvedInputText{Text: strings.Join(cleaned, "\n"), SourcePaths: cleaned}, nil
	}
	if raw {
		return resolvedInputText{Text: cleaned[0], SourcePath: cleaned[0]}, nil
	}
	return resolveInputPath(cleaned[0])
}

func resolveInputPath(path string) (resolvedInputText, error) {
	if strings.EqualFold(filepath.Ext(path), ".pgo") {
		return resolvedInputText{Text: path, SourcePath: path}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return resolvedInputText{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	fileText, err := sanitizePastedText(string(data))
	if err != nil {
		return resolvedInputText{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return resolvedInputText{Text: fileText, SourcePath: path}, nil
}

func pastedFilePaths(text string) ([]string, bool, error) {
	if paths, multiple, err := pastedFilePathLines(text); multiple {
		return paths, true, err
	}
	tokens, err := splitDroppedPathList(text)
	if err != nil {
		return nil, true, err
	}
	if len(tokens) < 2 {
		return nil, false, nil
	}
	paths := make([]string, 0, len(tokens))
	for _, token := range tokens {
		path, ok, pathErr := pastedFilePath(token)
		if pathErr != nil {
			return nil, true, pathErr
		}
		if !ok {
			return nil, false, nil
		}
		paths = append(paths, path)
	}
	return paths, true, nil
}

func pastedFilePathLines(text string) ([]string, bool, error) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) < 2 {
		return nil, false, nil
	}
	paths := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		path, ok, err := pastedFilePath(line)
		if !ok {
			return nil, false, nil
		}
		if err != nil {
			return nil, true, err
		}
		paths = append(paths, path)
	}
	if len(paths) < 2 {
		return nil, false, nil
	}
	return paths, true, nil
}

func splitDroppedPathList(text string) ([]string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	var tokens []string
	var current strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if token := strings.TrimSpace(current.String()); token != "" {
			tokens = append(tokens, token)
		}
		current.Reset()
	}
	runes := []rune(text)
	for index, r := range runes {
		if quote != 0 {
			if r == quote {
				quote = 0
				continue
			}
			current.WriteRune(r)
			continue
		}
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote = r
		case r == '\\':
			// Preserve Windows path separators. POSIX drag/drop commonly uses
			// a backslash only to escape whitespace or quotes.
			if index+1 < len(runes) && (unicode.IsSpace(runes[index+1]) || runes[index+1] == '\'' || runes[index+1] == '"') {
				escaped = true
			} else {
				current.WriteRune(r)
			}
		case unicode.IsSpace(r):
			flush()
		default:
			current.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("file path quote is not closed")
	}
	if escaped {
		current.WriteRune('\\')
	}
	flush()
	return tokens, nil
}

func resolveInputFileText(text string) (string, error) {
	input, err := resolveInputFile(text)
	if err != nil {
		return "", err
	}
	return input.Text, nil
}

func pageInput(raw bool, text string) (resolvedInputText, error) {
	if raw {
		return resolvedInputText{Text: strings.TrimSpace(text)}, nil
	}
	return resolveInputFile(text)
}

func pageInputText(raw bool, text string) (string, error) {
	input, err := pageInput(raw, text)
	if err != nil {
		return "", err
	}
	return input.Text, nil
}

func showInputFileError(status *pasteStatus, err error) {
	if status == nil || err == nil {
		return
	}
	status.view.SetTextColor(colorMuted)
	status.view.SetText("File read failed: " + err.Error())
	if status.focus != nil {
		status.focus()
	}
}

func pastedFilePath(text string) (string, bool, error) {
	path := strings.TrimSpace(text)
	if path == "" || strings.ContainsAny(path, "\n\r\t") {
		return "", false, nil
	}
	quoted := false
	fileURL := false
	if len(path) >= 1 {
		first := path[0]
		if first == '"' || first == '\'' {
			if len(path) < 2 || path[len(path)-1] != first {
				return "", true, fmt.Errorf("file path quote is not closed")
			}
			quoted = true
			path = strings.TrimSpace(path[1 : len(path)-1])
		}
	}
	if path == "" {
		return "", false, nil
	}
	if strings.HasPrefix(strings.ToLower(path), "file://") {
		fileURL = true
		u, err := url.Parse(path)
		if err != nil {
			return "", false, fmt.Errorf("parse dropped file path: %w", err)
		}
		path = u.Path
		if runtime.GOOS == "windows" && strings.HasPrefix(path, "/") && len(path) >= 3 && path[2] == ':' {
			path = path[1:]
		}
		if u.Host != "" && runtime.GOOS == "windows" {
			if len(u.Host) == 2 && u.Host[1] == ':' {
				path = u.Host + filepath.FromSlash(path)
			} else {
				path = `\\` + u.Host + filepath.FromSlash(path)
			}
		}
	}
	path = filepath.Clean(filepath.FromSlash(path))
	looksLikePath := quoted || fileURL || filepath.IsAbs(path) || strings.ContainsAny(path, `\/`)
	if !looksLikePath {
		return "", false, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return path, true, err
	}
	if info.IsDir() {
		return "", false, fmt.Errorf("dropped path is a folder, not a text file")
	}
	return path, true, nil
}

func sanitizePastedText(text string) (string, error) {
	if text == "" {
		return "", fmt.Errorf("clipboard is empty")
	}
	if !utf8.ValidString(text) {
		return "", fmt.Errorf("clipboard does not contain valid UTF-8 text")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = stripANSIEscapeSequences(text)

	var builder strings.Builder
	builder.Grow(len(text))
	for _, r := range text {
		switch {
		case r == '\uFEFF' || r == '\u200B' || r == '\u200C' || r == '\u200D':
			continue
		case r == '\n' || r == '\t':
			builder.WriteRune(r)
		case r >= ' ' && r != 0x7f:
			builder.WriteRune(r)
		default:
			return "", fmt.Errorf("clipboard contains non-text control characters")
		}
	}
	cleaned := strings.TrimRight(builder.String(), "\n")
	if strings.TrimSpace(cleaned) == "" {
		return "", fmt.Errorf("clipboard has no pasteable text")
	}
	return cleaned, nil
}

func stripANSIEscapeSequences(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if runes[i] != 0x1b {
			builder.WriteRune(runes[i])
			continue
		}
		i++
		if i >= len(runes) {
			break
		}
		if runes[i] == '[' {
			for i+1 < len(runes) {
				i++
				if runes[i] >= '@' && runes[i] <= '~' {
					break
				}
			}
			continue
		}
	}
	return builder.String()
}

func conciseActionLabel(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = fallback
	}
	lower := strings.ToLower(value)
	for _, prefix := range []string{"use ", "select ", "choose "} {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(value[len(prefix):])
		}
	}
	switch lower {
	case "continue", "confirm", "next":
		return fallback
	case "done all":
		return ButtonExportAll
	case "generate file":
		return ButtonExport
	case "generate all":
		return ButtonExportAll
	case "write txt", "write fasta":
		return "Save FASTA"
	default:
		return value
	}
}
