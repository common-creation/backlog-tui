package ui

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/blacktop/go-termimg"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/common-creation/backlog-tui/internal/api"
	"github.com/common-creation/backlog-tui/internal/config"
	"github.com/kenzo0107/backlog"

	glamour "charm.land/glamour/v2"
	glamourstyles "charm.land/glamour/v2/styles"
)

// View states
type viewState int

const (
	stateProfileSelect viewState = iota
	stateProjectList
	stateIssueList
	stateIssueDetail
	stateAttachmentSelect
	stateImagePreview
	stateIssueKeyInput
	stateSortSelect
	stateKeywordInput
)

// Sort option for issue list
type sortOption struct {
	label string
	sort  backlog.Sort
	order backlog.Order
}

var sortOptions = []sortOption{
	{"Updated (newest first)", backlog.SortUpdated, backlog.OrderDesc},
	{"Updated (oldest first)", backlog.SortUpdated, backlog.OrderAsc},
	{"Created (newest first)", backlog.SortCreated, backlog.OrderDesc},
	{"Created (oldest first)", backlog.SortCreated, backlog.OrderAsc},
}

type sortItem struct{ opt sortOption }

func (i sortItem) Title() string       { return i.opt.label }
func (i sortItem) Description() string { return "" }
func (i sortItem) FilterValue() string { return i.opt.label }

// --- List items ---

type profileItem struct{ profile config.Profile }

func (i profileItem) Title() string       { return i.profile.Name }
func (i profileItem) Description() string { return i.profile.BaseURL }
func (i profileItem) FilterValue() string { return i.profile.Name }

type projectItem struct{ project *backlog.Project }

func (i projectItem) Title() string       { return deref(i.project.Name) }
func (i projectItem) Description() string { return deref(i.project.ProjectKey) }
func (i projectItem) FilterValue() string {
	return deref(i.project.Name) + " " + deref(i.project.ProjectKey)
}

type issueItem struct{ issue *backlog.Issue }

func (i issueItem) Title() string {
	return fmt.Sprintf("[%s] %s", deref(i.issue.IssueKey), deref(i.issue.Summary))
}

func (i issueItem) Description() string {
	var parts []string
	if i.issue.Status != nil && i.issue.Status.Name != nil {
		parts = append(parts, *i.issue.Status.Name)
	}
	if i.issue.Priority != nil && i.issue.Priority.Name != nil {
		parts = append(parts, *i.issue.Priority.Name)
	}
	if i.issue.Assignee != nil && i.issue.Assignee.Name != nil {
		parts = append(parts, *i.issue.Assignee.Name)
	}
	return strings.Join(parts, " | ")
}

func (i issueItem) FilterValue() string {
	return deref(i.issue.IssueKey) + " " + deref(i.issue.Summary)
}

// Attachment info for the attachment selector
type attachmentInfo struct {
	id        int
	name      string
	size      int
	commentID int // 0 for issue-level
	issueKey  string
}

type attachmentItem struct{ info attachmentInfo }

func (i attachmentItem) Title() string { return i.info.name }
func (i attachmentItem) Description() string {
	var parts []string
	if i.info.size > 0 {
		parts = append(parts, formatSize(i.info.size))
	}
	if i.info.commentID > 0 {
		parts = append(parts, "comment")
	}
	if isImageFile(i.info.name) {
		parts = append(parts, "[preview]")
	}
	return strings.Join(parts, " | ")
}
func (i attachmentItem) FilterValue() string { return i.info.name }

// --- Messages ---

type projectsLoadedMsg struct{ projects []*backlog.Project }
type issuesLoadedMsg struct{ issues []*backlog.Issue }
type moreIssuesLoadedMsg struct{ issues []*backlog.Issue }
type issueLoadedMsg struct {
	issue       *backlog.Issue
	attachments []*backlog.Attachment
	comments    []api.Comment
}
type imagePreviewMsg struct {
	img *termimg.Image
	err error
}
type directIssueLoadedMsg struct {
	project     *backlog.Project
	issue       *backlog.Issue
	attachments []*backlog.Attachment
	comments    []api.Comment
}
type errMsg struct{ err error }

// --- App model ---

type App struct {
	state              viewState
	stateBeforeLoading viewState
	profileFromCLI     bool
	credentials        *config.Credentials
	selectedProfile    config.Profile
	selectedProject    *backlog.Project
	client             *backlog.Client
	apiClient          *api.Client

	profileList    *list.Model
	projectList    *list.Model
	issueList      *list.Model
	attachmentList *list.Model
	detail         viewport.Model
	imageWidget    *termimg.ImageWidget
	spinner        spinner.Model

	allAttachments   []attachmentInfo
	attLinePositions []int
	imagePreviewName string

	currentIssue       *backlog.Issue
	currentAttachments []*backlog.Attachment
	currentComments    []api.Comment
	selectedAttIdx     int
	returnFromPreview  viewState

	issueKeyInput    textinput.Model
	stateBeforeInput viewState
	openIssueKey     string

	issueSort     backlog.Sort
	issueOrder    backlog.Order
	sortList      *list.Model
	issueOffset   int
	issueHasMore  bool
	isLoadingMore bool
	issueKeyword  string
	keywordInput  textinput.Model

	loading    bool
	loadingMsg string
	err        error

	width, height int
}

func NewApp(creds *config.Credentials, profileName string, openIssueKey string) *App {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))

	app := &App{
		credentials:  creds,
		spinner:      s,
		openIssueKey: openIssueKey,
		issueSort:    backlog.SortUpdated,
		issueOrder:   backlog.OrderDesc,
	}

	if profileName != "" {
		for _, p := range creds.Profiles {
			if p.Name == profileName {
				app.selectedProfile = p
				app.profileFromCLI = true
				app.client = backlog.New(p.APIKey, p.BaseURL)
				app.apiClient = api.NewClient(p.BaseURL, p.APIKey)
				app.loading = true
				if openIssueKey != "" {
					app.loadingMsg = "Loading issue..."
				} else {
					app.loadingMsg = "Loading projects..."
				}
				app.stateBeforeLoading = stateProfileSelect
				return app
			}
		}
	}

	items := make([]list.Item, len(creds.Profiles))
	for i, p := range creds.Profiles {
		items[i] = profileItem{profile: p}
	}
	l := list.New(items, list.NewDefaultDelegate(), 0, 0)
	l.Title = "Select Profile"
	l.SetFilteringEnabled(false)
	app.profileList = &l
	app.state = stateProfileSelect

	return app
}

func (a *App) Init() tea.Cmd {
	if a.loading {
		if a.openIssueKey != "" {
			return tea.Batch(a.spinner.Tick, a.fetchDirectIssue(a.openIssueKey))
		}
		return tea.Batch(a.spinner.Tick, a.fetchProjects())
	}
	return nil
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Store window size
	if wsm, ok := msg.(tea.WindowSizeMsg); ok {
		a.width = wsm.Width
		a.height = wsm.Height
		if a.profileList != nil {
			a.profileList.SetSize(wsm.Width, wsm.Height)
		}
		if a.projectList != nil {
			a.projectList.SetSize(wsm.Width, wsm.Height)
		}
		if a.issueList != nil {
			a.issueList.SetSize(wsm.Width, wsm.Height)
		}
		if a.attachmentList != nil {
			a.attachmentList.SetSize(wsm.Width, wsm.Height)
		}
		if a.sortList != nil {
			a.sortList.SetSize(wsm.Width, wsm.Height)
		}
		if a.state == stateIssueDetail {
			a.detail.Width = wsm.Width
			a.detail.Height = wsm.Height - 4
		}
		if a.state == stateImagePreview && a.imageWidget != nil {
			a.imageWidget.SetSize(wsm.Width, wsm.Height-4)
		}
	}

	// Global key handling
	if km, ok := msg.(tea.KeyMsg); ok {
		if km.String() == "ctrl+c" {
			return a, tea.Quit
		}
		if a.err != nil {
			a.err = nil
			return a.recoverFromError()
		}
	}

	// Handle async messages
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if a.loading {
			var cmd tea.Cmd
			a.spinner, cmd = a.spinner.Update(msg)
			return a, cmd
		}
		return a, nil
	case projectsLoadedMsg:
		return a.onProjectsLoaded(msg)
	case issuesLoadedMsg:
		return a.onIssuesLoaded(msg)
	case moreIssuesLoadedMsg:
		return a.onMoreIssuesLoaded(msg)
	case issueLoadedMsg:
		return a.onIssueLoaded(msg)
	case imagePreviewMsg:
		return a.onImagePreview(msg)
	case directIssueLoadedMsg:
		return a.onDirectIssueLoaded(msg)
	case errMsg:
		a.loading = false
		a.err = msg.err
		a.state = a.stateBeforeLoading
		return a, nil
	}

	if a.loading {
		return a, nil
	}

	// State-specific updates
	switch a.state {
	case stateProfileSelect:
		return a.updateProfileSelect(msg)
	case stateProjectList:
		return a.updateProjectList(msg)
	case stateIssueList:
		return a.updateIssueList(msg)
	case stateIssueDetail:
		return a.updateIssueDetail(msg)
	case stateAttachmentSelect:
		return a.updateAttachmentSelect(msg)
	case stateImagePreview:
		return a.updateImagePreview(msg)
	case stateIssueKeyInput:
		return a.updateIssueKeyInput(msg)
	case stateSortSelect:
		return a.updateSortSelect(msg)
	case stateKeywordInput:
		return a.updateKeywordInput(msg)
	}

	return a, nil
}

func (a *App) View() string {
	if a.err != nil {
		errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
		return fmt.Sprintf("\n  %s %v\n\n  Press any key to go back.\n", errStyle.Render("Error:"), a.err)
	}

	if a.loading {
		return fmt.Sprintf("\n  %s %s\n", a.spinner.View(), a.loadingMsg)
	}

	headerStyle := lipgloss.NewStyle().Bold(true).Padding(0, 1)
	footerStyle := lipgloss.NewStyle().Faint(true).Padding(0, 1)

	switch a.state {
	case stateProfileSelect:
		if a.profileList != nil {
			return a.profileList.View()
		}
	case stateProjectList:
		if a.projectList != nil {
			return a.projectList.View()
		}
	case stateIssueList:
		if a.issueList != nil {
			return a.issueList.View()
		}
	case stateIssueDetail:
		header := headerStyle.Render("Issue Detail")
		footerText := "↑/↓: scroll • esc: back"
		if len(a.allAttachments) > 0 {
			footerText += fmt.Sprintf(" • tab/shift+tab: attachments (%d)", len(a.allAttachments))
			footerText += " • a: list • enter: preview"
		}
		footer := footerStyle.Render(footerText)
		return fmt.Sprintf("%s\n%s\n%s", header, a.detail.View(), footer)
	case stateAttachmentSelect:
		if a.attachmentList != nil {
			return a.attachmentList.View()
		}
	case stateImagePreview:
		header := headerStyle.Render(a.imagePreviewName)
		footer := footerStyle.Render("esc: close")
		imgView := ""
		if a.imageWidget != nil {
			imgView, _ = a.imageWidget.Render()
		}
		return fmt.Sprintf("%s\n%s\n%s", header, imgView, footer)
	case stateIssueKeyInput:
		header := headerStyle.Render("Open Issue")
		footer := footerStyle.Render("enter: open • esc: cancel")
		return fmt.Sprintf("%s\n\n  %s\n\n%s", header, a.issueKeyInput.View(), footer)
	case stateSortSelect:
		if a.sortList != nil {
			return a.sortList.View()
		}
	case stateKeywordInput:
		header := headerStyle.Render("Keyword Search")
		hint := "enter: search • esc: cancel"
		if a.issueKeyword != "" {
			hint += " • empty to clear"
		}
		footer := footerStyle.Render(hint)
		return fmt.Sprintf("%s\n\n  %s\n\n%s", header, a.keywordInput.View(), footer)
	}

	return ""
}

// --- State handlers ---

func (a *App) updateProfileSelect(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			item, ok := a.profileList.SelectedItem().(profileItem)
			if ok {
				a.selectedProfile = item.profile
				a.client = backlog.New(item.profile.APIKey, item.profile.BaseURL)
				a.apiClient = api.NewClient(item.profile.BaseURL, item.profile.APIKey)
				a.loading = true
				a.loadingMsg = "Loading projects..."
				a.stateBeforeLoading = stateProfileSelect
				return a, tea.Batch(a.spinner.Tick, a.fetchProjects())
			}
		case "esc", "q":
			return a, tea.Quit
		}
	}

	var cmd tea.Cmd
	*a.profileList, cmd = a.profileList.Update(msg)
	return a, cmd
}

func (a *App) updateProjectList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			if a.projectList.FilterState() != list.Filtering {
				item, ok := a.projectList.SelectedItem().(projectItem)
				if ok {
					a.selectedProject = item.project
					a.issueKeyword = ""
					a.loading = true
					a.loadingMsg = "Loading issues..."
					a.stateBeforeLoading = stateProjectList
					return a, tea.Batch(a.spinner.Tick, a.fetchIssues())
				}
			}
		case "esc":
			if a.projectList.FilterState() == list.Unfiltered {
				if a.profileFromCLI {
					return a, tea.Quit
				}
				a.state = stateProfileSelect
				return a, nil
			}
		case "o":
			if a.projectList.FilterState() != list.Filtering {
				return a.openIssueKeyInput(stateProjectList)
			}
		}
	}

	var cmd tea.Cmd
	*a.projectList, cmd = a.projectList.Update(msg)
	return a, cmd
}

func (a *App) updateIssueList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			if a.issueList.FilterState() != list.Filtering {
				item, ok := a.issueList.SelectedItem().(issueItem)
				if ok {
					a.loading = true
					a.loadingMsg = "Loading issue detail..."
					a.stateBeforeLoading = stateIssueList
					return a, tea.Batch(a.spinner.Tick, a.fetchIssue(deref(item.issue.IssueKey)))
				}
			}
		case "esc":
			if a.issueList.FilterState() == list.Unfiltered {
				if a.projectList == nil {
					a.loading = true
					a.loadingMsg = "Loading projects..."
					a.stateBeforeLoading = stateIssueList
					return a, tea.Batch(a.spinner.Tick, a.fetchProjects())
				}
				a.state = stateProjectList
				return a, nil
			}
		case "o":
			if a.issueList.FilterState() != list.Filtering {
				return a.openIssueKeyInput(stateIssueList)
			}
		case "s":
			if a.issueList.FilterState() != list.Filtering {
				return a.openSortSelect()
			}
		case "w":
			if a.issueList.FilterState() != list.Filtering {
				return a.openKeywordInput()
			}
		}
	}

	var cmd tea.Cmd
	*a.issueList, cmd = a.issueList.Update(msg)

	if a.issueHasMore && !a.isLoadingMore &&
		a.issueList.FilterState() != list.Filtering &&
		a.issueList.Paginator.OnLastPage() {
		a.isLoadingMore = true
		return a, tea.Batch(cmd, a.fetchMoreIssues())
	}

	return a, cmd
}

func (a *App) updateIssueDetail(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "esc", "q":
			if a.issueList == nil {
				a.loading = true
				a.loadingMsg = "Loading issues..."
				a.stateBeforeLoading = stateProjectList
				return a, tea.Batch(a.spinner.Tick, a.fetchIssues())
			}
			a.state = stateIssueList
			return a, nil
		case "o":
			return a.openIssueKeyInput(stateIssueDetail)
		case "a":
			if len(a.allAttachments) > 0 {
				items := make([]list.Item, len(a.allAttachments))
				for i, att := range a.allAttachments {
					items[i] = attachmentItem{info: att}
				}
				l := list.New(items, list.NewDefaultDelegate(), a.width, a.height)
				l.Title = "Attachments"
				l.SetFilteringEnabled(true)
				a.attachmentList = &l
				a.state = stateAttachmentSelect
				return a, nil
			}
		case "tab":
			if len(a.allAttachments) > 0 {
				a.selectedAttIdx++
				if a.selectedAttIdx >= len(a.allAttachments) {
					a.selectedAttIdx = 0
				}
				a.refreshDetail()
				return a, nil
			}
		case "shift+tab":
			if len(a.allAttachments) > 0 {
				if a.selectedAttIdx <= 0 {
					a.selectedAttIdx = len(a.allAttachments) - 1
				} else {
					a.selectedAttIdx--
				}
				a.refreshDetail()
				return a, nil
			}
		case "enter":
			if a.selectedAttIdx >= 0 && a.selectedAttIdx < len(a.allAttachments) {
				att := a.allAttachments[a.selectedAttIdx]
				if isImageFile(att.name) {
					a.loading = true
					a.loadingMsg = "Loading preview..."
					a.imagePreviewName = att.name
					a.stateBeforeLoading = stateIssueDetail
					a.returnFromPreview = stateIssueDetail
					return a, tea.Batch(a.spinner.Tick, a.fetchImagePreview(att))
				}
			}
		}
	}

	var cmd tea.Cmd
	a.detail, cmd = a.detail.Update(msg)
	return a, cmd
}

func (a *App) updateAttachmentSelect(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			if a.attachmentList.FilterState() != list.Filtering {
				item, ok := a.attachmentList.SelectedItem().(attachmentItem)
				if ok && isImageFile(item.info.name) {
					a.loading = true
					a.loadingMsg = "Loading preview..."
					a.imagePreviewName = item.info.name
					a.stateBeforeLoading = stateAttachmentSelect
					a.returnFromPreview = stateAttachmentSelect
					return a, tea.Batch(a.spinner.Tick, a.fetchImagePreview(item.info))
				}
			}
		case "esc":
			if a.attachmentList.FilterState() == list.Unfiltered {
				a.state = stateIssueDetail
				return a, nil
			}
		}
	}

	var cmd tea.Cmd
	*a.attachmentList, cmd = a.attachmentList.Update(msg)
	return a, cmd
}

func (a *App) updateImagePreview(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		if km.String() == "esc" || km.String() == "q" {
			a.state = a.returnFromPreview
			return a, nil
		}
	}

	return a, nil
}

func (a *App) openIssueKeyInput(from viewState) (tea.Model, tea.Cmd) {
	ti := textinput.New()
	ti.Placeholder = "Issue key (e.g., PROJECT-123)"
	ti.CharLimit = 100
	a.issueKeyInput = ti
	a.stateBeforeInput = from
	a.state = stateIssueKeyInput
	return a, a.issueKeyInput.Focus()
}

func (a *App) updateIssueKeyInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			issueKey := strings.TrimSpace(a.issueKeyInput.Value())
			if issueKey == "" {
				return a, nil
			}
			a.loading = true
			a.loadingMsg = "Loading issue..."
			a.stateBeforeLoading = a.stateBeforeInput
			return a, tea.Batch(a.spinner.Tick, a.fetchDirectIssue(issueKey))
		case "esc":
			a.state = a.stateBeforeInput
			return a, nil
		}
	}

	var cmd tea.Cmd
	a.issueKeyInput, cmd = a.issueKeyInput.Update(msg)
	return a, cmd
}

func (a *App) openSortSelect() (tea.Model, tea.Cmd) {
	items := make([]list.Item, len(sortOptions))
	currentIdx := 0
	for i, opt := range sortOptions {
		items[i] = sortItem{opt: opt}
		if opt.sort == a.issueSort && opt.order == a.issueOrder {
			currentIdx = i
		}
	}
	l := list.New(items, list.NewDefaultDelegate(), a.width, a.height)
	l.Title = "Sort Issues"
	l.SetFilteringEnabled(false)
	l.Select(currentIdx)
	a.sortList = &l
	a.state = stateSortSelect
	return a, nil
}

func (a *App) updateSortSelect(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			item, ok := a.sortList.SelectedItem().(sortItem)
			if ok {
				a.issueSort = item.opt.sort
				a.issueOrder = item.opt.order
				a.loading = true
				a.loadingMsg = "Loading issues..."
				a.stateBeforeLoading = stateIssueList
				return a, tea.Batch(a.spinner.Tick, a.fetchIssues())
			}
		case "esc":
			a.state = stateIssueList
			return a, nil
		}
	}

	var cmd tea.Cmd
	*a.sortList, cmd = a.sortList.Update(msg)
	return a, cmd
}

func (a *App) openKeywordInput() (tea.Model, tea.Cmd) {
	ti := textinput.New()
	ti.Placeholder = "Search keyword"
	ti.CharLimit = 200
	ti.SetValue(a.issueKeyword)
	a.keywordInput = ti
	a.state = stateKeywordInput
	return a, a.keywordInput.Focus()
}

func (a *App) updateKeywordInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "enter":
			keyword := strings.TrimSpace(a.keywordInput.Value())
			a.issueKeyword = keyword
			a.loading = true
			a.loadingMsg = "Loading issues..."
			a.stateBeforeLoading = stateIssueList
			return a, tea.Batch(a.spinner.Tick, a.fetchIssues())
		case "esc":
			a.state = stateIssueList
			return a, nil
		}
	}

	var cmd tea.Cmd
	a.keywordInput, cmd = a.keywordInput.Update(msg)
	return a, cmd
}

// --- Data loaded handlers ---

func (a *App) onProjectsLoaded(msg projectsLoadedMsg) (tea.Model, tea.Cmd) {
	a.loading = false
	items := make([]list.Item, len(msg.projects))
	for i, p := range msg.projects {
		items[i] = projectItem{project: p}
	}
	l := list.New(items, list.NewDefaultDelegate(), a.width, a.height)
	l.Title = fmt.Sprintf("Projects (%s)", a.selectedProfile.Name)
	l.SetFilteringEnabled(true)
	l.AdditionalShortHelpKeys = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open issue")),
		}
	}
	a.projectList = &l
	a.state = stateProjectList
	return a, nil
}

func (a *App) onIssuesLoaded(msg issuesLoadedMsg) (tea.Model, tea.Cmd) {
	a.loading = false
	a.issueOffset = len(msg.issues)
	a.issueHasMore = len(msg.issues) == 100
	a.isLoadingMore = false
	items := make([]list.Item, len(msg.issues))
	for i, issue := range msg.issues {
		items[i] = issueItem{issue: issue}
	}
	l := list.New(items, list.NewDefaultDelegate(), a.width, a.height)
	title := fmt.Sprintf("Issues - %s", deref(a.selectedProject.Name))
	if a.issueKeyword != "" {
		title += fmt.Sprintf(" [keyword: %s]", a.issueKeyword)
	}
	l.Title = title
	l.AdditionalShortHelpKeys = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open issue")),
			key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sort")),
			key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "keyword search")),
		}
	}
	l.SetFilteringEnabled(true)
	a.issueList = &l
	a.state = stateIssueList
	return a, nil
}

func (a *App) onMoreIssuesLoaded(msg moreIssuesLoadedMsg) (tea.Model, tea.Cmd) {
	a.isLoadingMore = false
	a.issueOffset += len(msg.issues)
	a.issueHasMore = len(msg.issues) == 100

	if a.issueList != nil && len(msg.issues) > 0 {
		currentItems := a.issueList.Items()
		for _, issue := range msg.issues {
			currentItems = append(currentItems, issueItem{issue: issue})
		}
		cmd := a.issueList.SetItems(currentItems)
		return a, cmd
	}
	return a, nil
}

func (a *App) onIssueLoaded(msg issueLoadedMsg) (tea.Model, tea.Cmd) {
	a.loading = false
	issueKey := deref(msg.issue.IssueKey)

	// Store data for re-rendering
	a.currentIssue = msg.issue
	a.currentAttachments = msg.attachments
	a.currentComments = msg.comments
	a.selectedAttIdx = -1

	// Collect all attachments
	var allAtts []attachmentInfo
	for _, att := range msg.attachments {
		if att.ID != nil && att.Name != nil {
			size := 0
			if att.Size != nil {
				size = *att.Size
			}
			allAtts = append(allAtts, attachmentInfo{
				id:       *att.ID,
				name:     *att.Name,
				size:     size,
				issueKey: issueKey,
			})
		}
	}
	for _, c := range msg.comments {
		for _, att := range c.Attachments {
			allAtts = append(allAtts, attachmentInfo{
				id:        att.ID,
				name:      att.Name,
				commentID: c.ID,
				issueKey:  issueKey,
			})
		}
	}
	a.allAttachments = allAtts

	a.detail = viewport.New(a.width, a.height-4)
	a.refreshDetail()
	a.state = stateIssueDetail
	return a, nil
}

func (a *App) onDirectIssueLoaded(msg directIssueLoadedMsg) (tea.Model, tea.Cmd) {
	if a.selectedProject == nil || *a.selectedProject.ID != *msg.project.ID {
		a.selectedProject = msg.project
		a.issueList = nil
	}
	return a.onIssueLoaded(issueLoadedMsg{
		issue:       msg.issue,
		attachments: msg.attachments,
		comments:    msg.comments,
	})
}

func (a *App) onImagePreview(msg imagePreviewMsg) (tea.Model, tea.Cmd) {
	a.loading = false
	if msg.err != nil {
		a.err = msg.err
		a.state = a.returnFromPreview
		return a, nil
	}
	widget := termimg.NewImageWidget(msg.img)
	widget.SetSize(a.width, a.height-4).SetProtocol(termimg.Auto)
	a.imageWidget = widget
	a.state = stateImagePreview
	return a, nil
}

// --- Error recovery ---

func (a *App) recoverFromError() (tea.Model, tea.Cmd) {
	switch a.state {
	case stateProfileSelect:
		if a.profileFromCLI {
			return a, tea.Quit
		}
		return a, nil
	case stateProjectList:
		if a.profileFromCLI {
			return a, tea.Quit
		}
		a.state = stateProfileSelect
		return a, nil
	case stateIssueList:
		a.state = stateProjectList
		return a, nil
	case stateIssueDetail:
		if a.issueList != nil {
			a.state = stateIssueList
		} else {
			a.state = stateProjectList
		}
		return a, nil
	case stateIssueKeyInput:
		a.state = a.stateBeforeInput
		return a, nil
	case stateAttachmentSelect:
		return a, nil
	case stateImagePreview:
		a.state = a.returnFromPreview
		return a, nil
	}
	return a, nil
}

// --- Commands ---

func (a *App) fetchProjects() tea.Cmd {
	client := a.client
	return func() tea.Msg {
		projects, err := client.GetProjects(&backlog.GetProjectsOptions{
			Archived: backlog.Bool(false),
		})
		if err != nil {
			return errMsg{err: err}
		}
		return projectsLoadedMsg{projects: projects}
	}
}

func (a *App) fetchIssues() tea.Cmd {
	client := a.client
	projectID := *a.selectedProject.ID
	sort := a.issueSort
	order := a.issueOrder
	keyword := a.issueKeyword
	return func() tea.Msg {
		opts := &backlog.GetIssuesOptions{
			ProjectIDs: []int{projectID},
			Sort:       sort,
			Order:      order,
			Count:      backlog.Int(100),
		}
		if keyword != "" {
			opts.Keyword = backlog.String(keyword)
		}
		issues, err := client.GetIssues(opts)
		if err != nil {
			return errMsg{err: err}
		}
		return issuesLoadedMsg{issues: issues}
	}
}

func (a *App) fetchMoreIssues() tea.Cmd {
	client := a.client
	projectID := *a.selectedProject.ID
	sort := a.issueSort
	order := a.issueOrder
	offset := a.issueOffset
	keyword := a.issueKeyword
	return func() tea.Msg {
		opts := &backlog.GetIssuesOptions{
			ProjectIDs: []int{projectID},
			Sort:       sort,
			Order:      order,
			Count:      backlog.Int(100),
			Offset:     backlog.Int(offset),
		}
		if keyword != "" {
			opts.Keyword = backlog.String(keyword)
		}
		issues, err := client.GetIssues(opts)
		if err != nil {
			return moreIssuesLoadedMsg{issues: nil}
		}
		return moreIssuesLoadedMsg{issues: issues}
	}
}

func (a *App) fetchIssue(issueKey string) tea.Cmd {
	client := a.client
	apiClient := a.apiClient
	return func() tea.Msg {
		issue, err := client.GetIssue(issueKey)
		if err != nil {
			return errMsg{err: err}
		}

		attachments, err := client.GetIssueAttachments(issueKey)
		if err != nil {
			return errMsg{err: err}
		}

		comments, err := apiClient.GetComments(issueKey)
		if err != nil {
			return errMsg{err: err}
		}

		return issueLoadedMsg{
			issue:       issue,
			attachments: attachments,
			comments:    comments,
		}
	}
}

func (a *App) fetchImagePreview(att attachmentInfo) tea.Cmd {
	client := a.client

	return func() tea.Msg {
		var buf bytes.Buffer
		err := client.GetIssueAttachment(att.issueKey, att.id, &buf)
		if err != nil {
			return imagePreviewMsg{err: err}
		}

		img, err := termimg.From(bytes.NewReader(buf.Bytes()))
		if err != nil {
			return imagePreviewMsg{err: err}
		}
		return imagePreviewMsg{img: img}
	}
}

func (a *App) fetchDirectIssue(issueKey string) tea.Cmd {
	client := a.client
	apiClient := a.apiClient
	projectKey := extractProjectKey(issueKey)

	return func() tea.Msg {
		project, err := client.GetProject(projectKey)
		if err != nil {
			return errMsg{err: err}
		}

		issue, err := client.GetIssue(issueKey)
		if err != nil {
			return errMsg{err: err}
		}

		attachments, err := client.GetIssueAttachments(issueKey)
		if err != nil {
			return errMsg{err: err}
		}

		comments, err := apiClient.GetComments(issueKey)
		if err != nil {
			return errMsg{err: err}
		}

		return directIssueLoadedMsg{
			project:     project,
			issue:       issue,
			attachments: attachments,
			comments:    comments,
		}
	}
}

// --- Helpers ---

func renderMarkdown(content string, width int) string {
	if content == "" {
		return ""
	}

	renderWidth := width - 4
	if renderWidth < 20 {
		renderWidth = 20
	}

	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(glamourstyles.DarkStyleConfig),
		glamour.WithWordWrap(renderWidth),
	)
	if err != nil {
		return content
	}

	rendered, err := renderer.Render(content)
	if err != nil {
		return content
	}

	return strings.TrimRight(rendered, "\n")
}

func extractProjectKey(issueKey string) string {
	idx := strings.LastIndex(issueKey, "-")
	if idx < 0 {
		return issueKey
	}
	return issueKey[:idx]
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func isImageFile(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func formatSize(size int) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
}

func (a *App) refreshDetail() {
	content, linePositions := formatIssueDetail(a.currentIssue, a.currentAttachments, a.currentComments, a.selectedAttIdx, a.width)
	a.attLinePositions = linePositions
	a.detail.SetContent(content)

	if a.selectedAttIdx >= 0 && a.selectedAttIdx < len(linePositions) {
		line := linePositions[a.selectedAttIdx]
		top := a.detail.YOffset
		bottom := top + a.detail.Height
		if line < top || line >= bottom {
			offset := line - a.detail.Height/2
			if offset < 0 {
				offset = 0
			}
			a.detail.YOffset = offset
		}
	}
}

func formatIssueDetail(issue *backlog.Issue, attachments []*backlog.Attachment, comments []api.Comment, selectedIdx int, width int) (string, []int) {
	var b strings.Builder
	var attLinePositions []int
	attIdx := 0
	lines := 0

	write := func(s string) {
		b.WriteString(s)
		lines += strings.Count(s, "\n")
	}

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("170"))
	labelStyle := lipgloss.NewStyle().Bold(true).Width(16)
	separatorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	sectionStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("cyan"))
	subSectionStyle := lipgloss.NewStyle().Bold(true)
	commentMetaStyle := lipgloss.NewStyle().Faint(true)
	attachStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	selectedStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)

	write(titleStyle.Render(fmt.Sprintf("[%s] %s", deref(issue.IssueKey), deref(issue.Summary))) + "\n")
	write(separatorStyle.Render(strings.Repeat("━", 60)) + "\n")
	write("\n")

	writeField := func(label, value string) {
		if value != "" {
			write(labelStyle.Render(label+":") + " " + value + "\n")
		}
	}

	if issue.Status != nil {
		writeField("Status", deref(issue.Status.Name))
	}
	if issue.IssueType != nil {
		writeField("Type", deref(issue.IssueType.Name))
	}
	if issue.Priority != nil {
		writeField("Priority", deref(issue.Priority.Name))
	}
	if issue.Assignee != nil {
		writeField("Assignee", deref(issue.Assignee.Name))
	}
	if issue.CreatedUser != nil {
		writeField("Created By", deref(issue.CreatedUser.Name))
	}
	if issue.Created != nil {
		writeField("Created", issue.Created.Format("2006-01-02 15:04"))
	}
	if issue.Updated != nil {
		writeField("Updated", issue.Updated.Format("2006-01-02 15:04"))
	}
	writeField("Start Date", deref(issue.StartDate))
	writeField("Due Date", deref(issue.DueDate))

	if issue.EstimatedHours != nil {
		writeField("Estimated", fmt.Sprintf("%.1fh", *issue.EstimatedHours))
	}
	if issue.ActualHours != nil {
		writeField("Actual", fmt.Sprintf("%.1fh", *issue.ActualHours))
	}

	if len(issue.Milestone) > 0 {
		var names []string
		for _, m := range issue.Milestone {
			if m.Name != nil {
				names = append(names, *m.Name)
			}
		}
		if len(names) > 0 {
			writeField("Milestone", strings.Join(names, ", "))
		}
	}

	if len(issue.Category) > 0 {
		var names []string
		for _, c := range issue.Category {
			if c.Name != nil {
				names = append(names, *c.Name)
			}
		}
		if len(names) > 0 {
			writeField("Category", strings.Join(names, ", "))
		}
	}

	// Description
	write("\n")
	write(separatorStyle.Render(strings.Repeat("━", 60)) + "\n")
	write("\n")

	desc := deref(issue.Description)
	if desc == "" {
		desc = "(No description)"
	}
	write(renderMarkdown(desc, width) + "\n")

	// Attachments
	if len(attachments) > 0 {
		write("\n")
		write(separatorStyle.Render(strings.Repeat("━", 60)) + "\n")
		write(sectionStyle.Render(fmt.Sprintf("Attachments (%d)", len(attachments))) + "\n")
		write(separatorStyle.Render(strings.Repeat("━", 60)) + "\n")
		write("\n")

		for _, att := range attachments {
			name := deref(att.Name)
			size := 0
			if att.Size != nil {
				size = *att.Size
			}
			attLinePositions = append(attLinePositions, lines)
			prefix := "  - "
			style := attachStyle
			if attIdx == selectedIdx {
				prefix = "  > "
				style = selectedStyle
			}
			write(style.Render(fmt.Sprintf("%s%s (%s)", prefix, name, formatSize(size))) + "\n")
			attIdx++
		}
	}

	// Comments
	if len(comments) > 0 {
		write("\n")
		write(separatorStyle.Render(strings.Repeat("━", 60)) + "\n")
		write(sectionStyle.Render(fmt.Sprintf("Comments (%d)", len(comments))) + "\n")
		write(separatorStyle.Render(strings.Repeat("━", 60)) + "\n")

		for i, c := range comments {
			if c.Content == "" && len(c.Attachments) == 0 {
				continue
			}

			write("\n")

			// Author and date
			author := ""
			if c.CreatedUser != nil {
				author = c.CreatedUser.Name
			}
			write(commentMetaStyle.Render(fmt.Sprintf("#%d  %s  %s", i+1, author, c.Created.Format("2006-01-02 15:04"))) + "\n")

			// Comment attachments
			if len(c.Attachments) > 0 {
				write("\n")
				write(subSectionStyle.Render(fmt.Sprintf("## Attachments (%d)", len(c.Attachments))) + "\n")
				write("\n")
				for _, att := range c.Attachments {
					attLinePositions = append(attLinePositions, lines)
					prefix := "  "
					style := attachStyle
					if attIdx == selectedIdx {
						prefix = "> "
						style = selectedStyle
					}
					write(style.Render(fmt.Sprintf("%s%s", prefix, att.Name)) + "\n")
					attIdx++
				}
			}

			if c.Content != "" {
				if len(c.Attachments) > 0 {
					write("\n")
					write(subSectionStyle.Render("## Comment") + "\n")
				}
				write(renderMarkdown(c.Content, width) + "\n")
			}
		}
	}

	return b.String(), attLinePositions
}
