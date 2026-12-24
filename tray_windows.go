package main

import (
	_ "embed"
	"time"

	"fyne.io/systray"
)

var (
	//go:embed assets/tray-idle.ico
	trayIdleIcon []byte
	//go:embed assets/tray-running.ico
	trayRunningIcon []byte
)

// trayEvery is how often the tray icon's tooltip is refreshed.
const trayEvery = 30 * time.Second

// runTray shows Clockwork's icon in the notification area until the server
// stops. It must run on the main goroutine.
func runTray(a *app, served <-chan struct{}) {
	systray.Run(func() { a.trayLoop(served) }, nil)
}

func (a *app) trayLoop(served <-chan struct{}) {
	systray.SetIcon(trayIdleIcon)
	systray.SetTooltip("Clockwork")
	systray.SetOnTapped(a.trayTapped)

	// What's running, which also opens Clockwork.
	task := systray.AddMenuItem("No timer running", "")
	task.Disable()
	epic := systray.AddMenuItem("", "")
	epic.Hide()
	systray.AddSeparator()
	open := systray.AddMenuItem("Open Clockwork", "")
	stop := systray.AddMenuItem("Stop timer", "")
	systray.AddSeparator()
	header := systray.AddMenuItem("Switch to", "")
	header.Disable()
	recent := make([]*systray.MenuItem, trayRecent)
	clicks := make(chan int)
	for i := range recent {
		recent[i] = systray.AddMenuItem("", "")
		recent[i].Hide()
		go func(i int) {
			for range recent[i].ClickedCh {
				clicks <- i
			}
		}(i)
	}
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit Clockwork", "")

	var shown []trayTask
	running := false
	refresh := func() {
		v := a.trayView()
		if v.Running != running || shown == nil {
			if v.Running {
				systray.SetIcon(trayRunningIcon)
			} else {
				systray.SetIcon(trayIdleIcon)
			}
		}
		running = v.Running
		systray.SetTooltip(v.Tooltip)
		if v.Running {
			stop.Enable()
			task.Enable()
			go a.findRunningEpic()
		} else {
			stop.Disable()
			task.Disable()
		}
		taskText, epicText := v.Now()
		task.SetTitle(taskText)
		if epicText != "" {
			epic.SetTitle(epicText)
			epic.Show()
		} else {
			epic.Hide()
		}
		shown = v.Recent
		if shown == nil {
			shown = []trayTask{}
		}
		if len(shown) == 0 {
			header.Hide()
		} else {
			header.Show()
		}
		for i, item := range recent {
			if i < len(shown) {
				item.SetTitle(shown[i].Label())
				item.Show()
			} else {
				item.Hide()
			}
		}
	}
	refresh()

	tick := time.NewTicker(trayEvery)
	defer tick.Stop()
	for {
		select {
		case <-served:
			systray.Quit()
			return
		case <-open.ClickedCh:
			a.openPage("/")
		case <-task.ClickedCh:
			a.openPage("/")
		case <-epic.ClickedCh:
			a.openPage("/")
		case <-stop.ClickedCh:
			a.trayStop()
			refresh()
		case i := <-clicks:
			if i < len(shown) {
				a.trayStart(shown[i])
			}
			refresh()
		case <-quit.ClickedCh:
			closeWindows()
			if a.shutdown != nil {
				go a.shutdown()
			}
		case <-tick.C:
			refresh()
		case <-a.trayPoke:
			refresh()
		}
	}
}
