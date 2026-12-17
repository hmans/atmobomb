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
	ready := a.phase == revealing
	width := a.width()
	age := time.Since(a.burst).Seconds()
	if ready && age >= windup {
		rows := []string{a.header(fmt.Sprintf("%d accounts ready for review", len(a.list)))}
		rows = append(rows, blastRows(width, a.h-2, age, a.radius)...)
		return a.screen(append(rows, mint.Render("enter review   q quit")))
	}
	wide := width >= 68 && a.h >= 15
	col := width
	if wide {
		col -= 28
	}
	stages := []int{connect, follows, blocks, fetch, analyze}
	labels := []string{"Connect", "Follows", "Blocks", "Thread", "Decisions", "Apply blocks"}
	hint := "q cancel"
	if a.phase == writing {
		stages = []int{connect, follows, blocks, apply}
		labels[connect] = "Sign in"
		hint = "ctrl+c stop · confirmed blocks remain"
	} else if a.mode == modeDemo {
		hint = "enter skip   q quit"
	}
	if ready {
		hint = "enter review"
	}
	if a.cancelling {
		hint = "Stopping…"
	}
	var panel []string
	add := func(line string) { panel = append(panel, ansi.Truncate(line, col, "…")) }
	title := "Scanning replies"
	if a.phase == writing {
		title = "Checking protection"
		if s.stage == apply {
			title = "Applying blocks"
		}
	}
	if ready {
		title = fmt.Sprintf("%d accounts ready for review", len(a.list))
	}
	add(accent.Render(title))
	add("")
	for _, i := range stages {
		symbol := muted.Render("○")
		label := muted.Render(labels[i])
		if i < s.stage || ready {
			symbol = mint.Render("✓")
			label = labels[i]
		} else if i == s.stage {
			symbol = gold.Render(string([]rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[int(seconds*10)%10]))
			label = gold.Bold(true).Render(labels[i])
		}
		detail := s.details[i]
		if i > s.stage && !ready {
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
			charge := 0.
			if ready {
				charge = max(0, age/windup)
			}
			art = orbitFrame(seconds, charge)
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
	rows := []string{header}
	if wide && a.h >= 23 && a.phase != writing {
		rows = append(rows, marquee(width, seconds, age, ready)...)
	} else {
		rows = append(rows, "")
	}
	rows = append(rows, panel...)
	if a.phase == writing && a.h >= 16 {
		rows = append(rows, mint.Render(fmt.Sprintf("%d selected · Follows protected", len(a.pending))))
	} else if a.phase != writing && a.h >= 16 {
		rows = append(rows, gold.Render("⚠  ")+transmission(s, seconds, ready))
	}
	if len(rows)+2 <= a.h {
		return a.screen(a.footer(rows, muted.Render(hint)))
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
	return a.screen(rows)
}

func transmission(s status, seconds float64, ready bool) string {
	if ready {
		return "THE THREAD HAS ACHIEVED FISSION. Your call, chief."
	}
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
