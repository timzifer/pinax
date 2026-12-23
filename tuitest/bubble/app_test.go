package bubble_test

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// app is a program with much of what such programs draw: tabs, a table, a form,
// bars, borders, gradients, links, wide characters and all text styles.
type app struct {
	cols, rows int
	tab        int
	table      table.Model
	name       textinput.Model
	greeting   string
	bar        progress.Model
	percent    float64
	help       help.Model
	dark       bool
}

var tabs = []string{"Table", "Form", "Styles"}

type step float64

var keys = []key.Binding{
	key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next")),
	key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "move")),
	key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
}

func newApp() *app {
	m := &app{help: help.New(), name: textinput.New(), bar: progress.New(progress.WithDefaultBlend(), progress.WithWidth(30))}
	m.name.Placeholder = "your name"
	m.name.SetVirtualCursor(false)
	m.table = table.New(table.WithFocused(true), table.WithHeight(6), table.WithWidth(44),
		table.WithColumns([]table.Column{{Title: "City", Width: 14}, {Title: "Country", Width: 12}, {Title: "Mio.", Width: 6}}),
		table.WithRows([]table.Row{{"東京", "Japan", "37.4"}, {"Delhi", "India", "28.5"}, {"上海", "China", "25.6"}, {"São Paulo", "Brazil", "21.7"},
			{"Ciudad de México", "Mexico", "21.6"}, {"القاهرة", "Egypt", "20.1"}, {"Köln", "Germany", "1.1"}}))
	return m
}

func (m *app) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.cols, m.rows = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case step:
		m.percent = float64(msg)
	case tea.MouseClickMsg:
		x := 1
		for i, t := range tabs {
			w := len(t) + 4
			if msg.Y <= 2 && msg.X >= x && msg.X < x+w {
				return m, m.open(i)
			}
			x += w
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "tab":
			return m, m.open((m.tab + 1) % len(tabs))
		case "enter":
			if m.tab == 1 {
				m.greeting = "Hello, " + m.name.Value() + "!"
				return m, nil
			}
		}
	}
	var cmd tea.Cmd
	switch m.tab {
	case 0:
		m.table, cmd = m.table.Update(msg)
	case 1:
		m.name, cmd = m.name.Update(msg)
	}
	return m, cmd
}

func (m *app) open(tab int) tea.Cmd {
	m.tab = tab
	if tab == 1 {
		return m.name.Focus()
	}
	m.name.Blur()
	return nil
}

func (m *app) View() tea.View {
	if m.cols == 0 {
		return tea.NewView("")
	}
	purple := lipgloss.Color("#7D56F4")
	var bar []string
	for i, t := range tabs {
		s := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).BorderForeground(lipgloss.Color("240"))
		if i == m.tab {
			s = s.Bold(true).Foreground(lipgloss.Color("#FFFDF5")).Background(purple).BorderForeground(purple)
		}
		bar = append(bar, s.Render(t))
	}
	head := lipgloss.NewStyle().MarginLeft(1).Render(lipgloss.JoinHorizontal(lipgloss.Top, bar...))

	var body string
	y := lipgloss.Height(head) + 1
	v := tea.NewView("")
	switch m.tab {
	case 0:
		body = m.table.View()
	case 1:
		body = m.name.View() + "\n\n" + m.greeting + "\n\n" + m.bar.ViewAs(m.percent)
		if c := m.name.Cursor(); c != nil {
			c.X += 3
			c.Y += y
			v.Cursor = c
		}
	case 2:
		body = styles()
	}
	box := lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForegroundBlend(lipgloss.Color("#FF5F87"), purple, lipgloss.Color("#00D7D7")).
		Padding(0, 2).Width(m.cols).Height(max(3, m.rows-y))
	mode := map[bool]string{true: "dark", false: "light"}[m.dark]
	v.SetContent(lipgloss.JoinVertical(lipgloss.Left, head, box.Render(body), " "+m.help.ShortHelpView(keys)+"  "+mode))
	v.AltScreen, v.MouseMode, v.WindowTitle = true, tea.MouseModeCellMotion, "pinax: "+tabs[m.tab]
	return v
}

func styles() string {
	s := lipgloss.NewStyle
	var b strings.Builder
	b.WriteString(strings.Join([]string{s().Bold(true).Render("bold"), s().Italic(true).Render("italic"), s().Faint(true).Render("faint"),
		s().Reverse(true).Render(" reverse "), s().Strikethrough(true).Render("strike"), s().Underline(true).Render("underline"),
		s().UnderlineStyle(lipgloss.UnderlineCurly).UnderlineColor(lipgloss.Color("#FF5F87")).Render("curly"),
		s().Hyperlink("https://example.com/").Render("link")}, " ") + "\n\n")
	for i := range 16 {
		b.WriteString(s().Background(lipgloss.Color(fmt.Sprint(i))).Render("  "))
	}
	b.WriteString("\n")
	for _, c := range lipgloss.Blend1D(48, lipgloss.Color("#FF0000"), lipgloss.Color("#00FF00"), lipgloss.Color("#0000FF")) {
		b.WriteString(s().Foreground(c).Render("█"))
	}
	b.WriteString("\n\n世界 😀 👍🏽 👩‍👩‍👧 🇩🇪 ❤️ é │ all of it in line\n")
	b.WriteString("▁▂▃▄▅▆▇█ ⣀⣤⣶⣿ ▖▗▘▙ ░▒▓ ╭─╮ │ still in line")
	return b.String()
}
