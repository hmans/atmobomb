package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (a *application) View() tea.View {
	if a.phase == countdown {
		return a.countdownView(time.Since(a.countdownStart))
	}
	if a.phase == complete {
		return a.receiptView()
	}
	if a.phase == reviewing {
		if a.graphics.view != nil {
			return *a.graphics.view
		}
		return a.review.View()
	}
	s := a.progress.read()
	elapsed := time.Since(a.started)
	seconds := elapsed.Seconds()
	if a.still {
		seconds = 0
	}
	width := a.width()
	if a.phase == scanning {
		width = min(width, 84)
	}
	wide := width >= 68 && a.h >= 15
	col := width
	if wide {
		col -= 28
	}
	stages := []int{connect, follows, blocks, fetch, analyze}
	labels := []string{"Connect", "Follows", "Blocks", "Thread", "Decisions", "Apply blocks"}
	hint := "esc back   q quit"
	if a.phase == writing {
		stages = []int{connect, follows, blocks, apply}
		labels[connect] = "Sign in"
		hint = "ctrl+c stop · confirmed blocks remain"
	} else if a.mode == modeDemo {
		hint = "enter skip   esc back   q quit"
	}

	if a.cancelling {
		hint = "Stopping…"
	}
	var panel []string
	add := func(line string) { panel = append(panel, ansi.Truncate(line, col, "…")) }
	title := "Scanning replies"
	if a.reopening != nil {
		title = fmt.Sprintf("Updating saved thread · %d replies", len(a.reopening.t.Replies))
		if s.stage == analyze {
			title = "Analyzing saved thread"
		}
	}
	if a.phase == writing {
		title = "Checking protection"
		if s.stage == apply {
			title = "Applying blocks"
		}
	}

	add(accent.Render(title))
	add("")
	for _, i := range stages {
		symbol := muted.Render("○")
		label := muted.Render(labels[i])
		if i < s.stage {
			symbol = mint.Render("✓")
			label = labels[i]
		} else if i == s.stage {
			symbol = gold.Render(string([]rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[int(seconds*10)%10]))
			label = gold.Bold(true).Render(labels[i])
		}
		detail := s.details[i]
		if i > s.stage {
			detail = ""
		}
		add(symbol + "  " + label + strings.Repeat(" ", max(1, col-3-len(labels[i])-ansi.StringWidth(detail))) + clean(detail))
	}
	add("")
	n := max(1, col-6)
	if s.total > 0 {
		pct := min(100, 100*s.done/s.total)
		fill := min(n, n*s.done/s.total)
		add(mint.Render(strings.Repeat("━", fill)) + muted.Render(strings.Repeat("─", n-fill)) + fmt.Sprintf("  %3d%%", pct))
	} else {
		pos := int((math.Sin(seconds*3) + 1) * float64(n-1) / 2)
		add(muted.Render(strings.Repeat("─", pos)) + gold.Render("◆") + muted.Render(strings.Repeat("─", n-pos-1)))
	}
	if a.phase != writing {
		info := "OpenRouter / " + clean(a.p.Model)
		if a.mode == modeDemo {
			info = "Offline sample · no network"
		}
		if a.mode != modeDemo && a.meter != nil {
			b := a.meter.read()
			if b.Stop != "" {
				info = b.Stop
			} else if a.key == "" {
				info = "Local only · no API charges"
			} else if a.p.Images.Enabled {
				info += " + images"
			}
		}
		add(muted.Render(info))
	}
	if wide {
		var art []string
		if a.phase == writing {
			art = gremlin(int(seconds*8), true, true)
			for i := range art {
				art[i] = "    " + art[i]
			}
			art = append(art, striped(25, int(seconds*8)), accent.Render("  DISCOURSE DISPOSAL"))
			for i := range art {
				art[i] = fit(art[i], 25)
			}
		}
		if a.phase != writing {
			art = orbitFrame(seconds)
		}
		for len(panel) < len(art) {
			panel = append(panel, "")
		}
		for i, row := range art {
			panel[i] = row + "   " + panel[i]
		}
	}
	clock := fmt.Sprintf("%02d:%02d", int(elapsed.Minutes()), int(elapsed.Seconds())%60)
	if a.mode != modeDemo && a.meter != nil && width >= 40 {
		b := a.meter.read()
		clock = fmt.Sprintf("%s / $%.2f   %s", usd(b.Run), a.p.Budget.Run, clock)
	}
	header := a.header(clock)
	var body []string
	if width >= titleWidth && a.h >= 23 && a.phase == scanning {
		height := 7
		if !a.still {
			height += 2 * min(2, (a.h-23)/2)
		}
		body = marquee(width, height, seconds, false)
	} else if a.phase == writing {
		body = append(body, "")
	}
	body = append(body, panel...)
	showingQuotes := a.phase == scanning && !a.still && a.feed.hasQuotes()
	if a.h >= 16 {
		if a.phase == writing {
			body = append(body, mint.Render(fmt.Sprintf("%d selected · Follows protected", len(a.pending))))
		} else {
			caption := transmission(s, seconds)
			if showingQuotes {
				caption = ""
			}
			body = append(body, strings.Repeat(" ", max(0, (width-ansi.StringWidth(caption))/2))+caption)
		}
	}
	// Reserve one header and two footer rows. Center the entire animation
	// as a unit so the status columns stay put as the text changes.
	rows := []string{header}
	inset := strings.Repeat(" ", (a.width()-width)/2)
	if spare := a.h - len(body) - 3; spare >= 0 {
		if a.phase == scanning {
			pad := spare / 2
			if showingQuotes {
				pad = max(0, (spare-2)/2)
			}
			rows = append(rows, make([]string, pad)...)
		}
		for _, line := range body {
			rows = append(rows, inset+line)
		}
		return a.particleScreen(a.footer(rows, muted.Render(hint)), seconds)
	}
	if a.h < 10 {
		rows = []string{header}
		if a.h >= 6 {
			rows = append(rows, accent.Render(title))
		}
		rows = append(rows, panel[2+min(s.stage, len(stages)-1)])
		rows = append(rows, panel[3+len(stages)], hint)
	} else {
		rows = []string{header, accent.Render(title)}
		for _, line := range panel[2:] {
			if line != "" && len(rows) < a.h-1 {
				rows = append(rows, line)
			}
		}
		rows = append(rows, hint)
	}
	for i := 1; i < len(rows)-1; i++ {
		rows[i] = inset + rows[i]
	}
	return a.particleScreen(rows, seconds)
}

func transmission(s status, seconds float64) string {
	switch s.stage {
	case connect:
		return "Hello, Bluesky? Yes, it's the centrifuge again."
	case follows:
		return "Herding your mutuals into the lead-lined bouncy castle."
	case blocks:
		return "Taking attendance in the forbidden zone."
	case fetch:
		return "Lowering a microphone into the reply pit."
	}
	lines := []string{
		"The replies are now arguing with the Geiger counter.",
		"A man with a podcast has breached containment.",
		"One more “well actually” and we lose the eastern seaboard.",
		"The cooling pond is 97% discourse by volume.",
		"Someone just quote-posted the evacuation order.",
		"The core is typing. The core is still typing.",
		"We gave the algorithm a little clipboard. It ate it.",
		"Please remain indoors until the takes have cooled.",
	}
	if s.total > 0 && s.done*10 >= s.total*9 {
		return "Oh good. The sun is coming up. In the basement."
	}
	return lines[int(seconds/3)%len(lines)]
}
