package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Tick message for periodic updates
type tickMsg time.Time

// Model is our Bubble Tea model
type Model struct {
	width    int
	height   int
	metrics  *SystemMetrics
	err      error
	frame    int
}

// Init initializes the model
type initMsg struct{}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		func() tea.Msg { return initMsg{} },
		tickCmd(),
	)
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// Update handles messages
type errMsg struct{ err error }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case initMsg:
		// initial collect
		metrics, err := Collect()
		if err != nil {
			m.err = err
		} else {
			m.metrics = metrics
		}
		return m, nil

	case tickMsg:
		metrics, err := Collect()
		if err != nil {
			m.err = err
		} else {
			m.metrics = metrics
			m.frame++
		}
		return m, tickCmd()

	case errMsg:
		m.err = msg.err
	}

	return m, nil
}

// View renders the UI
func (m Model) View() string {
	if m.err != nil {
		return fmt.Sprintf("Error: %v\n", m.err)
	}
	if m.metrics == nil {
		return "Loading..."
	}

	// Styles
	var (
		// Colors
		primaryColor   = lipgloss.Color("#7aa2f7")
		successColor   = lipgloss.Color("#9ece6a")
		warningColor   = lipgloss.Color("#e0af68")
		dangerColor    = lipgloss.Color("#f7768e")
		textColor      = lipgloss.Color("#a9b1d6")
		mutedColor     = lipgloss.Color("#565f89")
		borderColor    = lipgloss.Color("#414868")
		bgHeaderColor  = lipgloss.Color("#1a1b26")

		// Base style
		baseStyle = lipgloss.NewStyle().Foreground(textColor)

		// Header
		headerStyle = lipgloss.NewStyle().
						Bold(true).
						Foreground(primaryColor).
						Background(bgHeaderColor).
						Padding(0, 1).
						Width(m.width)

		// Box / Panel
		boxStyle = lipgloss.NewStyle().
					BorderStyle(lipgloss.RoundedBorder()).
					BorderForeground(borderColor).
					Padding(0, 1).
					Width(m.width/2 - 2)

		// Label
		labelStyle = lipgloss.NewStyle().Foreground(mutedColor)

		// Value
		valueStyle = lipgloss.NewStyle().Foreground(textColor)

	)

	// Determine bar color based on value
	getBarColor := func(val float64) lipgloss.Color {
		if val >= 90 {
			return dangerColor
		}
		if val >= 70 {
			return warningColor
		}
		return successColor
	}

	renderBar := func(label string, percent float64, width int) string {
		if width < 10 {
			width = 10
		}
		filled := int(float64(width-10) * percent / 100.0)
		if filled < 0 {
			filled = 0
		}
		if filled > width-10 {
			filled = width - 10
		}
		empty := (width - 10) - filled
		color := getBarColor(percent)
		bar := lipgloss.NewStyle().Foreground(color).Render(strings.Repeat("█", filled)) +
			lipgloss.NewStyle().Foreground(mutedColor).Render(strings.Repeat("░", empty))
		return fmt.Sprintf("%-8s %s %5.1f%%", label, bar, percent)
	}

	// Header
	headerText := fmt.Sprintf(" gotop | %s | %s | uptime: %s | goroutines: %d | gc: %d ",
		m.metrics.Hostname,
		m.metrics.GoVersion,
		formatSeconds(m.metrics.Uptime),
		m.metrics.GoRoutines,
		m.metrics.GCNum,
	)
	header := headerStyle.Render(headerText)

	// CPU Panel
	cpuPanel := boxStyle.Width(m.width/2 - 2).Render(
		labelStyle.Render("CPU") + "\n" +
			renderBar("Total", m.metrics.CPUPercent, m.width/2-6) + "\n" +
			func() string {
				var lines []string
				for i, p := range m.metrics.PerCPU {
					if i >= 16 {
						break
					}
					label := fmt.Sprintf("CPU%d", i)
					lines = append(lines, renderBar(label, p, m.width/2-6))
				}
				return strings.Join(lines, "\n")
			}(),
	)

	// Memory Panel
	memPanel := boxStyle.Width(m.width/2 - 2).Render(
		labelStyle.Render("Memory") + "\n" +
			renderBar("RAM", m.metrics.MemPercent, m.width/2-6) + "\n" +
			fmt.Sprintf("%-8s %s / %s", "", formatBytes(m.metrics.MemUsed), formatBytes(m.metrics.MemTotal)) + "\n" +
			labelStyle.Render("Runtime") + "\n" +
			fmt.Sprintf("%-8s %s alloc", "", formatBytes(m.metrics.GoAlloc)) + "\n" +
			fmt.Sprintf("%-8s %s sys", "", formatBytes(m.metrics.GoSys)),
	)

	// Top row: CPU + Memory side by side
	topRow := lipgloss.JoinHorizontal(lipgloss.Top, cpuPanel, memPanel)

	// Load Panel
	loadText := labelStyle.Render("Load Average") + "\n"
	if m.metrics.Load1 == 0 && m.metrics.Load5 == 0 && m.metrics.Load15 == 0 {
		loadText += valueStyle.Render("N/A (not supported on this OS)")
	} else {
		loadText += fmt.Sprintf("1m  %6.2f\n5m  %6.2f\n15m %6.2f", m.metrics.Load1, m.metrics.Load5, m.metrics.Load15)
	}
	loadPanel := boxStyle.Width(m.width/2 - 2).Render(loadText)

	// Network Panel
	netText := labelStyle.Render("Network") + "\n" +
		fmt.Sprintf("Sent  %10s (%s/s)\n", formatBytes(m.metrics.NetSent), formatBytes(m.metrics.NetSentSpeed)) +
		fmt.Sprintf("Recv  %10s (%s/s)", formatBytes(m.metrics.NetRecv), formatBytes(m.metrics.NetRecvSpeed))
	netPanel := boxStyle.Width(m.width/2 - 2).Render(netText)

	// Middle row
	midRow := lipgloss.JoinHorizontal(lipgloss.Top, loadPanel, netPanel)

	// Processes Panel (full width)
	procHeader := fmt.Sprintf("%-8s %-20s %8s %8s %10s", "PID", "NAME", "CPU%", "MEM%", "RSS")
	var procLines []string
	procLines = append(procLines, labelStyle.Render(procHeader))
	for _, p := range m.metrics.Processes {
		name := p.Name
		if len(name) > 20 {
			name = name[:17] + "..."
		}
		line := fmt.Sprintf("%-8d %-20s %7.1f%% %7.1f%% %10s", p.PID, name, p.CPUPercent, p.MemPercent, formatBytes(p.RSS))
		procLines = append(procLines, valueStyle.Render(line))
	}
	procPanel := boxStyle.Width(m.width - 4).Render(
		labelStyle.Render("Top Processes") + "\n" +
			strings.Join(procLines, "\n"),
	)

	// Animation frame indicator (simple spinner)
	spinnerFrames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	spinner := spinnerFrames[m.frame%len(spinnerFrames)]
	footerStyle := lipgloss.NewStyle().Foreground(mutedColor).Width(m.width).Align(lipgloss.Right)
	footer := footerStyle.Render(fmt.Sprintf("%s updating every 1s | press q to quit ", spinner))

	// Combine all
	content := lipgloss.JoinVertical(lipgloss.Left,
		header,
		"",
		topRow,
		"",
		midRow,
		"",
		procPanel,
		"",
		footer,
	)

	return baseStyle.Render(content)
}
