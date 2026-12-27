package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	lipgloss "github.com/charmbracelet/lipgloss"

	"wireveil/internal/export"
	"wireveil/internal/proxy"
	"wireveil/internal/store"
	"wireveil/internal/transaction"
)

type transactionMsg struct {
	tx *transaction.Transaction
}

type replayDoneMsg struct {
	tx  *transaction.Transaction
	err error
}

type Model struct {
	proxy  *proxy.Proxy
	store  *store.Store
	txChan <-chan *transaction.Transaction

	width  int
	height int

	all        []*transaction.Transaction
	visible    []*transaction.Transaction
	selected   int
	listOffset int
	autoScroll bool

	filterInput textinput.Model
	filtering   bool
	filter      string

	diffBaseID  string
	diffMode    bool
	diffContent string

	tab      int // 0 request, 1 response
	viewport viewport.Model

	replaying bool
	statusMsg string
}

func NewModel(p *proxy.Proxy, st *store.Store, txChan <-chan *transaction.Transaction) Model {
	ti := textinput.New()
	ti.Placeholder = "filter by host, path, method, status"
	ti.CharLimit = 128
	vp := viewport.New(10, 10)
	m := Model{
		proxy:       p,
		store:       st,
		txChan:      txChan,
		filterInput: ti,
		viewport:    vp,
		autoScroll:  true,
	}
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{}
	if m.txChan != nil {
		cmds = append(cmds, waitForTx(m.txChan))
	}
	cmds = append(cmds, textinput.Blink)
	return tea.Batch(cmds...)
}

func waitForTx(ch <-chan *transaction.Transaction) tea.Cmd {
	return func() tea.Msg {
		tx := <-ch
		return transactionMsg{tx: tx}
	}
}

func replayCmd(p *proxy.Proxy, tx *transaction.Transaction) tea.Cmd {
	return func() tea.Msg {
		newTx, err := p.Replay(context.Background(), tx)
		return replayDoneMsg{tx: newTx, err: err}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.viewport.Width = m.inspectorWidth()
		m.viewport.Height = m.inspectorBodyHeight()
		m.updateViewportContent()
		return m, nil

	case tea.KeyMsg:
		if m.diffMode {
			if msg.String() == "esc" {
				m.diffMode = false
				m.updateViewportContent()
				return m, nil
			}
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
		if m.filtering {
			switch msg.String() {
			case "esc":
				m.filtering = false
				m.filter = ""
				m.filterInput.SetValue("")
				m.filterInput.Blur()
				m.rebuildVisible()
				m.updateViewportContent()
				return m, nil
			case "enter":
				m.filtering = false
				m.filterInput.Blur()
				return m, nil
			default:
				var cmd tea.Cmd
				m.filterInput, cmd = m.filterInput.Update(msg)
				m.filter = m.filterInput.Value()
				m.rebuildVisible()
				m.updateViewportContent()
				return m, cmd
			}
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "/":
			m.filtering = true
			m.filterInput.Focus()
			return m, textinput.Blink
		case "tab":
			m.tab = (m.tab + 1) % 2
			m.updateViewportContent()
			return m, nil
		case "j", "down":
			if len(m.visible) > 0 && m.selected < len(m.visible)-1 {
				m.selected++
				m.ensureVisible()
				m.autoScroll = m.selected == len(m.visible)-1
				m.updateViewportContent()
			}
			return m, nil
		case "k", "up":
			if len(m.visible) > 0 && m.selected > 0 {
				m.selected--
				m.ensureVisible()
				m.autoScroll = false
				m.updateViewportContent()
			}
			return m, nil
		case "g":
			if len(m.visible) > 0 {
				m.selected = 0
				m.listOffset = 0
				m.autoScroll = false
				m.updateViewportContent()
			}
			return m, nil
		case "G":
			if len(m.visible) > 0 {
				m.selected = len(m.visible) - 1
				m.ensureVisible()
				m.autoScroll = true
				m.updateViewportContent()
			}
			return m, nil
		case "c":
			if m.store != nil {
				m.store.Clear()
			}
			m.all = nil
			m.visible = nil
			m.selected = 0
			m.listOffset = 0
			m.autoScroll = true
			m.viewport.SetContent("")
			m.statusMsg = "cleared"
			return m, nil
		case "r":
			if len(m.visible) > 0 && !m.replaying {
				m.replaying = true
				m.statusMsg = "replaying..."
				tx := m.visible[m.selected]
				return m, replayCmd(m.proxy, tx)
			}
			return m, nil
		case "i":
			if m.proxy != nil {
				m.proxy.SetIntercept(!m.proxy.InterceptEnabled())
				if m.proxy.InterceptEnabled() {
					m.statusMsg = "intercept ON"
				} else {
					m.statusMsg = "intercept OFF"
				}
			}
			return m, nil
		case "f":
			if len(m.visible) > 0 && m.visible[m.selected].Pending && m.proxy != nil {
				m.proxy.DecideIntercept(m.visible[m.selected].ID, true)
				m.statusMsg = "forwarded"
			}
			return m, nil
		case "d":
			if len(m.visible) > 0 && m.visible[m.selected].Pending && m.proxy != nil {
				m.proxy.DecideIntercept(m.visible[m.selected].ID, false)
				m.statusMsg = "dropped"
			}
			return m, nil
		case "m":
			if len(m.visible) > 0 {
				m.diffBaseID = m.visible[m.selected].ID
				m.statusMsg = "diff base set"
			}
			return m, nil
		case "v":
			if m.diffBaseID != "" && len(m.visible) > 0 {
				baseTx := m.findTx(m.diffBaseID)
				curTx := m.visible[m.selected]
				if baseTx != nil && baseTx.ID != curTx.ID {
					baseBody := prettyBody(baseTx.ResponseBody, baseTx.ResponseHeaders)
					curBody := prettyBody(curTx.ResponseBody, curTx.ResponseHeaders)
					m.diffContent = UnifiedDiff(baseBody, curBody)
					m.diffMode = true
					m.viewport.SetContent(m.diffContent)
					m.viewport.GotoTop()
				}
			}
			return m, nil
		case "e":
			if len(m.visible) > 0 {
				name, err := export.ExportHAR(m.visible)
				if err != nil {
					m.statusMsg = "export failed: " + err.Error()
				} else {
					m.statusMsg = "saved " + name
				}
			}
			return m, nil
		}

	case transactionMsg:
		wasAtBottom := len(m.visible) == 0 || m.selected == len(m.visible)-1
		found := false
		for i, existing := range m.all {
			if existing.ID == msg.tx.ID {
				m.all[i] = msg.tx
				found = true
				break
			}
		}
		if !found {
			m.all = append(m.all, msg.tx)
		}
		m.rebuildVisible()
		if m.autoScroll || wasAtBottom {
			if len(m.visible) > 0 {
				m.selected = len(m.visible) - 1
			}
			m.autoScroll = true
		}
		m.ensureVisible()
		m.updateViewportContent()
		if m.txChan != nil {
			return m, waitForTx(m.txChan)
		}
		return m, nil

	case replayDoneMsg:
		m.replaying = false
		if msg.err != nil {
			m.statusMsg = "replay failed: " + msg.err.Error()
		} else {
			m.statusMsg = "replay done"
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	return m, cmd
}

func (m *Model) findTx(id string) *transaction.Transaction {
	for _, tx := range m.all {
		if tx.ID == id {
			return tx
		}
	}
	return nil
}

func (m *Model) rebuildVisible() {
	m.visible = m.visible[:0]
	needle := strings.ToLower(m.filter)
	for _, tx := range m.all {
		if needle == "" {
			m.visible = append(m.visible, tx)
			continue
		}
		hay := strings.ToLower(tx.Host + " " + tx.Path + " " + tx.Method + " " + fmt.Sprintf("%d", tx.StatusCode))
		if strings.Contains(hay, needle) {
			m.visible = append(m.visible, tx)
		}
	}
	if len(m.visible) == 0 {
		m.selected = 0
		return
	}
	if m.selected >= len(m.visible) {
		m.selected = len(m.visible) - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
}

func (m *Model) ensureVisible() {
	h := m.listHeight()
	if h <= 0 || len(m.visible) == 0 {
		return
	}
	if m.selected < m.listOffset {
		m.listOffset = m.selected
	}
	if m.selected >= m.listOffset+h {
		m.listOffset = m.selected - h + 1
	}
	if m.listOffset < 0 {
		m.listOffset = 0
	}
}

func (m *Model) updateViewportContent() {
	if len(m.visible) == 0 {
		m.viewport.SetContent("No transaction selected")
		return
	}
	if m.selected < 0 || m.selected >= len(m.visible) {
		return
	}
	tx := m.visible[m.selected]
	var content string
	if m.tab == 0 {
		content = "Method: " + tx.Method + "\n" +
			"URL: " + tx.URL + "\n" +
			"Host: " + tx.Host + "\n" +
			"Path: " + tx.Path + "\n\n" +
			"Headers:\n" + formatHeaders(tx.RequestHeaders) + "\n\n" +
			"Body:\n" + prettyBody(tx.RequestBody, tx.RequestHeaders)
	} else {
		status := fmt.Sprintf("%d %s", tx.StatusCode, httpStatusText(tx.StatusCode))
		content = "Status: " + status + "\n" +
			"Duration: " + fmt.Sprintf("%dms", tx.DurationMs()) + "\n" +
			"Replayed: " + fmt.Sprintf("%v", tx.Replayed) + "\n\n" +
			"Headers:\n" + formatHeaders(tx.ResponseHeaders) + "\n\n" +
			"Body:\n" + prettyBody(tx.ResponseBody, tx.ResponseHeaders)
	}
	m.viewport.SetContent(content)
	m.viewport.GotoTop()
}

func (m Model) View() string {
	if m.width == 0 {
		return "loading..."
	}
	header := m.renderHeader()
	var body string
	if m.width >= 90 {
		left := m.renderList(m.listWidth(), m.contentHeight())
		right := m.renderInspector(m.inspectorWidth(), m.contentHeight())
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	} else {
		top := m.renderList(m.width, m.listHeightTop())
		bottom := m.renderInspector(m.width, m.inspectorHeightBottom())
		body = lipgloss.JoinVertical(lipgloss.Left, top, bottom)
	}
	footer := m.renderFooter()
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m Model) renderHeader() string {
	addr := ":8080"
	if m.proxy != nil {
		addr = m.proxy.Addr
	}
	count := 0
	if m.store != nil {
		count = m.store.Count()
	}
	filterInd := ""
	if m.filter != "" {
		filterInd = "filter=" + m.filter
	}
	interceptInd := ""
	if m.proxy != nil && m.proxy.InterceptEnabled() {
		interceptInd = "INTERCEPT ON"
	}
	diffBaseInd := ""
	if m.diffBaseID != "" {
		diffBaseInd = "diff base=#" + shortID(m.diffBaseID)
	}
	replayInd := ""
	if m.replaying {
		replayInd = "replaying..."
	}
	if m.statusMsg != "" && !m.replaying {
		replayInd = m.statusMsg
	}
	parts := []string{
		lipgloss.NewStyle().Bold(true).Render("WireVeil"),
		addr,
		fmt.Sprintf("captured=%d", count),
	}
	if filterInd != "" {
		parts = append(parts, filterInd)
	}
	if interceptInd != "" {
		parts = append(parts, interceptInd)
	}
	if diffBaseInd != "" {
		parts = append(parts, diffBaseInd)
	}
	if replayInd != "" {
		parts = append(parts, replayInd)
	}
	parts = append(parts, "j/k move  / filter  tab switch  r replay  c clear  q quit")
	return styleHeader.Render(strings.Join(parts, "  |  "))
}

func (m Model) listWidth() int {
	if m.width >= 90 {
		return m.width * 2 / 5
	}
	return m.width
}

func (m Model) inspectorWidth() int {
	if m.width >= 90 {
		return m.width - m.listWidth()
	}
	return m.width
}

func (m Model) contentHeight() int {
	h := m.height - 1 - 1 // header + footer
	if h < 4 {
		h = 4
	}
	return h
}

func (m Model) listHeightTop() int {
	h := m.contentHeight() / 2
	if h < 3 {
		h = 3
	}
	return h
}

func (m Model) inspectorHeightBottom() int {
	h := m.contentHeight() - m.listHeightTop()
	if h < 3 {
		h = 3
	}
	return h
}

func (m Model) listHeight() int {
	if m.width >= 90 {
		return m.contentHeight()
	}
	return m.listHeightTop()
}

func (m Model) inspectorBodyHeight() int {
	// header line + tab line + borders
	h := m.contentHeight() - 4
	if m.width < 90 {
		h = m.inspectorHeightBottom() - 4
	}
	if h < 3 {
		h = 3
	}
	return h
}

func (m Model) renderList(width, height int) string {
	lines := []string{}
	end := m.listOffset + height
	if end > len(m.visible) {
		end = len(m.visible)
	}
	for i := m.listOffset; i < end; i++ {
		tx := m.visible[i]
		prefix := "  "
		if i == m.selected {
			prefix = "> "
		}
		dur := fmt.Sprintf("%dms", tx.DurationMs())
		hostPath := tx.Host + tx.Path
		hostPath = truncate(hostPath, width-28)
		line := fmt.Sprintf("%s#%-4s %-7s %-4s %-7s %s",
			prefix,
			shortID(tx.ID),
			methodStyle(tx.Method).Render(tx.Method),
			statusStyle(tx.StatusCode).Render(fmt.Sprintf("%d", tx.StatusCode)),
			dur,
			hostPath,
		)
		if tx.Replayed {
			line += " [R]"
		}
		if i == m.selected {
			line = styleSelected.Render(line)
		}
		lines = append(lines, line)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	content := strings.Join(lines, "\n")
	return styleBorder.Width(width).Height(height).Render(content)
}

func (m Model) renderInspector(width, height int) string {
	if len(m.visible) == 0 || m.selected < 0 || m.selected >= len(m.visible) {
		content := "No transaction selected"
		return styleBorder.Width(width).Height(height).Render(content)
	}
	tx := m.visible[m.selected]
	tabReq := "Request"
	tabResp := "Response"
	if m.tab == 0 {
		tabReq = styleTabActive.Render(tabReq)
		tabResp = styleTabInactive.Render(tabResp)
	} else {
		tabReq = styleTabInactive.Render(tabReq)
		tabResp = styleTabActive.Render(tabResp)
	}
	headerLine := fmt.Sprintf("#%s  %s  %s", shortID(tx.ID), tx.Method, tx.Host)
	tabLine := tabReq + "  " + tabResp
	body := m.viewport.View()
	content := headerLine + "\n" + tabLine + "\n" + body
	return styleBorder.Width(width).Height(height).Render(content)
}

func (m Model) renderFooter() string {
	if m.filtering {
		return m.filterInput.View()
	}
	return styleMuted.Render("j/k nav  / filter  tab switch  i intercept  f fwd  d drop  m mark  v diff  e export  r replay  c clear  q quit")
}

func httpStatusText(code int) string {
	// minimal status text
	switch code {
	case 200:
		return "OK"
	case 201:
		return "Created"
	case 204:
		return "No Content"
	case 301:
		return "Moved Permanently"
	case 302:
		return "Found"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 500:
		return "Internal Server Error"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	default:
		return ""
	}
}
