package main

import (
	"os/exec"
	"runtime"

	tea "charm.land/bubbletea/v2"
)

type browserResult struct{ err error }

func (m review) currentPost() post {
	if m.showMemes && !m.pictureView {
		ref := m.memes[m.groupPos].members[m.member]
		return m.list[ref.account].items[ref.reply].Post
	}
	return m.list[m.pos].items[m.item].Post
}

func (m review) openPost() tea.Cmd {
	if m.mode == modeDemo || (m.showMemes && !m.pictureView && len(m.memes[m.groupPos].members) == 0) {
		return nil
	}
	// Capture the active reply before the user moves to the next row.
	link := m.currentPost().link()
	return func() tea.Msg { return browserResult{launchBrowser(link)} }
}

func launchBrowser(link string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", link)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", link)
	default:
		cmd = exec.Command("xdg-open", link)
	}
	return cmd.Run()
}
