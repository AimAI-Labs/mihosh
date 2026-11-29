package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AimAI-Labs/mihosh/internal/app/service"
	"github.com/AimAI-Labs/mihosh/internal/infrastructure/config"
	"github.com/AimAI-Labs/mihosh/internal/ui/tui/messages"
	"github.com/AimAI-Labs/mihosh/pkg/i18n"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestGeoManagementLoadsFilesAndQueuesSelectedUpdate(t *testing.T) {
	t.Setenv("MIHOSH_CONFIG_DIR", t.TempDir())
	if err := config.Update(func(cfg *config.Config) error { cfg.Core.Mode = "managed"; return nil }); err != nil {
		t.Fatal(err)
	}
	path, err := config.ManagedMihomoConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "Country.mmdb"), []byte("database"), 0600); err != nil {
		t.Fatal(err)
	}
	svc := service.NewCoreService()
	defer svc.Close()
	s := NewState(svc, nil, nil)
	s.Status.Mode = "managed"
	initial, initialCmd := s.Update(coreKey("4"))
	defer initial.Close()
	if initial.Busy || initial.catalog.cancel == nil || initialCmd == nil {
		t.Fatal("opening Downloads with GEO focus did not request the version catalogue")
	}
	s.catalog.loaded = true
	s.catalog.firstPageFetched = time.Now()
	s, cmd := s.Update(coreKey("4"))
	if s.tab != 3 || cmd == nil || s.Busy {
		t.Fatal("GEO tab did not load without starting a download")
	}
	for _, child := range cmd().(tea.BatchMsg) {
		if msg, ok := child().(messages.CoreGeoDataMsg); ok {
			s, _ = s.Update(msg)
		}
	}
	if len(s.geoFiles) != 4 || !s.geoFiles[0].Exists || s.geoFiles[0].Size != 8 || s.geoFiles[1].Exists || s.geoErr != nil {
		t.Fatalf("incorrect file status: %+v, %v", s.geoFiles, s.geoErr)
	}
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, language := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(language)
		for _, width := range []int{24, 40, 80, 120} {
			for _, height := range []int{8, 16, 30} {
				view := s.Render(width, height)
				if lipgloss.Height(view) != height {
					t.Fatal("GEO view exceeded terminal height")
				}
				for _, line := range strings.Split(view, "\n") {
					if lipgloss.Width(line) > width || strings.Contains(line, "core.geo.") {
						t.Fatalf("invalid GEO view line: %q", line)
					}
				}
				header := strings.Split(s.layout(width, max(1, height-footerHeight)).content, "\n")
				if !strings.Contains(ansi.Strip(header[1]), i18n.T("core.tab.downloads")) {
					t.Fatalf("%s width=%d: Downloads is missing from the main tab row: %q", language, width, header[:3])
				}
			}
		}
	}
	page := s.layout(120, 30-footerHeight)
	first := page.actions[0]
	s, _ = s.Update(messages.PageMouseScrollMsg{
		X: first.x, Y: first.y - s.viewportOffset(page, 30-footerHeight), Width: 120, Height: 30,
	})
	if s.selected != 1 || !s.followSelection {
		t.Fatal("wheel did not select the next GEO file")
	}
	s, cmd = s.Update(coreKey("enter"))
	if !s.Editing || s.form != "geo-update" || s.Busy || cmd != nil {
		t.Fatal("selecting GEO file must open a confirmation dialog before downloading")
	}
	if rendered := ansi.Strip(s.Render(120, 30)); !strings.Contains(rendered, s.geoFiles[1].Name) {
		t.Fatalf("GEO confirmation dialog did not display target file %q: %q", s.geoFiles[1].Name, rendered)
	}
	// Esc cancels cleanly without downloading.
	s, cmd = s.Update(coreKey("esc"))
	if s.Editing || s.Busy || cmd != nil {
		t.Fatal("esc did not cancel GEO confirmation dialog")
	}
	// Clicking a GEO row also opens the confirmation dialog instead of starting a download immediately.
	page = s.layout(120, 30-footerHeight)
	hit := page.actions[1]
	s, cmd = s.Update(messages.PageMouseClickMsg{
		X: hit.x + 1, Y: hit.y - s.viewportOffset(page, 30-footerHeight), Width: 120, Height: 30,
	})
	if !s.Editing || s.form != "geo-update" || s.Busy || cmd != nil {
		t.Fatal("clicking GEO file must open a confirmation dialog before downloading")
	}
	// Clicking Cancel dismisses without downloading.
	dialogPage, _ := s.formDialog(120, 30)
	if len(dialogPage.controls) < 2 || dialogPage.controls[0].action != "confirm" || dialogPage.controls[1].action != "cancel" {
		t.Fatalf("expected confirm and cancel controls in GEO dialog, got %+v", dialogPage.controls)
	}
	cancelHit := dialogPage.controls[1].actionHit
	s, cmd = s.Update(messages.PageMouseClickMsg{X: cancelHit.x, Y: cancelHit.y, Width: 120, Height: 30})
	if s.Editing || s.Busy || cmd != nil {
		t.Fatal("cancel button did not dismiss GEO confirmation dialog")
	}
	// Clicking Confirm in the dialog starts the download.
	s, _ = s.Update(coreKey("enter"))
	dialogPage, _ = s.formDialog(120, 30)
	confirmHit := dialogPage.controls[0].actionHit
	s, cmd = s.Update(messages.PageMouseClickMsg{X: confirmHit.x, Y: confirmHit.y, Width: 120, Height: 30})
	defer s.Close()
	if s.Editing || !s.geoTask.Busy || cmd == nil {
		t.Fatal("confirmed GEO update was not queued")
	}
}

func TestGeoAndCoreDownloadsRunAndCancelIndependently(t *testing.T) {
	for _, geoFirst := range []bool{false, true} {
		s := releaseFixture(t)
		s.geoFiles = []service.GeoDataFile{{Key: "mmdb", Name: "Country.mmdb", Updatable: true}}
		first, second := 1, 3
		if geoFirst {
			first, second = second, first
		}
		for _, tab := range []int{first, second} {
			s = s.selectTab(tab)
			s, _ = s.Update(coreKey("enter"))
			if !s.Editing {
				t.Fatalf("tab %d: download confirmation was blocked", tab)
			}
			var cmd tea.Cmd
			s, cmd = s.Update(coreKey("enter"))
			if cmd == nil || s.Editing {
				t.Fatalf("tab %d: confirmed download did not start", tab)
			}
		}
		defer s.Close()
		coreID, geoID := s.generation, s.geoTask.generation
		if !s.Busy || !s.geoTask.Busy || coreID == geoID {
			t.Fatal("both downloads should have distinct active operations")
		}
		s.updates <- service.Progress{Downloaded: 1 << 20, Total: 4 << 20}
		s.geoTask.updates <- service.Progress{Downloaded: 2 << 20, Total: 4 << 20}
		for _, id := range []uint64{coreID, geoID} {
			s, _ = s.Update(messages.CoreProgressTickMsg{ID: id})
		}
		footer := ansi.Strip(s.footer(120, 30, false))
		if !strings.Contains(footer, "25%") || !strings.Contains(footer, "50%") {
			t.Fatalf("both downloads should display progress: %q", footer)
		}
		coreCancelled, geoCancelled := false, false
		coreCancel, geoCancel := s.cancel, s.geoTask.cancel
		s.cancel = func() { coreCancelled = true; coreCancel() }
		s.geoTask.cancel = func() { geoCancelled = true; geoCancel() }
		s = s.selectTab(3)
		s, _ = s.Update(coreKey("esc"))
		if coreCancelled || !geoCancelled {
			t.Fatal("Escape with GEO focused should cancel the GEO download only")
		}
		s, _ = s.Update(messages.CoreOperationMsg{ID: geoID, Action: "geo-update", Err: context.Canceled})
		if s.geoTask.Busy || s.AcceptsOperation(geoID) || !s.Busy || s.Err != nil || s.Progress.Downloaded != 1<<20 {
			t.Fatal("GEO completion interfered with the active core download")
		}
		s, _ = s.Update(coreKey("esc"))
		if !coreCancelled {
			t.Fatal("Escape should cancel the remaining core download")
		}
	}
}

func TestDownloadSectionsAreReachableUnderOneTab(t *testing.T) {
	i18n.Init()
	const height = 30
	s := releaseFixture(t)
	s.geoFiles = []service.GeoDataFile{{Key: "mmdb", Name: "Country.mmdb", Updatable: true}}
	for _, width := range []int{80, 120} {
		page := s.layout(width, height-footerHeight)
		if len(page.tabs) != 3 || len(page.releases) == 0 || len(page.actions) != 1 {
			t.Fatal("both download panels must be present with a single top-level tab row")
		}
		version, geo := page.releases[0], page.actions[0]
		if width >= 100 && (geo.x <= version.x || page.geoBounds.y != version.y-1) {
			t.Fatal("wide layout did not place the lists side by side")
		}
		if width < 100 && (geo.x != version.x || geo.y <= version.y) {
			t.Fatal("narrow layout did not stack GEO below the versions")
		}
		next, _ := s.Update(messages.PageMouseClickMsg{X: geo.x, Y: geo.y, Width: width, Height: height})
		if next.tab != 3 || !next.Editing || next.form != "geo-update" {
			t.Fatal("GEO row click did not open its confirmation from Downloads")
		}
		next, _ = next.Update(coreKey("esc"))
		next, _ = next.Update(coreKey("2"))
		if next.tab != 1 || next.Release.Tag != s.Release.Tag {
			t.Fatal("version focus did not restore the selected release")
		}
		next, _ = next.Update(coreKey("4"))
		next, _ = next.Update(coreKey("right"))
		if next.tab != 4 {
			t.Fatal("main navigation treated GEO as a separate tab")
		}
	}
}

func TestGeoEmptyAndCustomSourceDoNotStartDownloads(t *testing.T) {
	s := State{tab: 3}
	if next, cmd := s.Update(coreKey("enter")); next.Busy || cmd != nil {
		t.Fatal("empty GEO list started an operation")
	}
	s.geoFiles = []service.GeoDataFile{{Key: "mmdb", Updatable: false}}
	if next, cmd := s.Update(coreKey("enter")); next.Busy || cmd != nil {
		t.Fatal("custom source started an official download")
	}
	s.Editing, s.form, s.selected = true, "external", 2
	s, _ = s.Update(messages.CoreGeoDataMsg{Files: []service.GeoDataFile{{Key: "mmdb"}}})
	if s.selected != 2 {
		t.Fatal("background GEO response changed the selection in an open dialog")
	}
}

func TestGeoFilesPanelKeepsDirectoryAndRestartHintReachable(t *testing.T) {
	i18n.Init()
	root, err := os.MkdirTemp("", "mihosh-geo-view-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	t.Setenv("MIHOSH_CONFIG_DIR", root)
	s := releaseFixture(t)
	s.Status.Mode = "managed"
	s.geoFiles = []service.GeoDataFile{
		{Key: "mmdb", Name: "Country.mmdb", Updatable: true},
		{Key: "geoip", Name: "GeoIP.dat", Updatable: true},
		{Key: "geosite", Name: "GeoSite.dat", Updatable: true},
		{Key: "asn", Name: "ASN.mmdb", Updatable: true},
	}
	s = s.selectTab(3)
	page := s.layout(120, 26)
	lines := strings.Split(ansi.Strip(page.content), "\n")
	// The directory is wrapped to the panel width, so a long config path spans
	// several rows. Assert on its label (always the first body row) and on the
	// header region flattened without panel borders/padding, instead of expecting
	// the whole path on a single line.
	flatten := strings.NewReplacer(" ", "", "│", "", "╭", "", "╮", "", "╰", "", "╯", "", "─", "", "\n", "")
	header := ""
	for y := page.geoBounds.y + 1; y < page.actions[0].y && y < len(lines); y++ {
		header += ansi.Cut(lines[y], page.geoBounds.x, page.geoBounds.x+page.geoBounds.width)
	}
	directory := i18n.T("core.geo.directory") + ": " + filepath.Join(root, "runtime")
	if !strings.Contains(lines[page.geoBounds.y], i18n.T("core.geo.files")) ||
		!strings.Contains(flatten.Replace(header), flatten.Replace(directory)) ||
		page.actions[0].y <= page.geoBounds.y+1 {
		t.Fatal("GEO directory should be above the first selectable file")
	}
	s.selected = len(s.geoFiles) - 1
	view := strings.Split(ansi.Strip(s.Render(80, 22)), "\n")
	if !strings.Contains(flatten.Replace(strings.Join(view, "\n")), filepath.Join(root, "runtime")) ||
		!strings.Contains(view[len(view)-1], "z "+i18n.T("core.action.restart")) {
		t.Fatalf("GEO directory or restart help is unreachable: %q", view)
	}
}

func TestDownloadConnectionSettingsStaysAboveBothPanels(t *testing.T) {
	i18n.Init()
	t.Cleanup(func() { i18n.SetLanguageOverride("") })
	for _, language := range []string{"zh-CN", "en-US"} {
		i18n.SetLanguageOverride(language)
		for _, width := range []int{40, 80, 120} {
			const height = 16
			s := releaseFixture(t)
			s.geoFiles = []service.GeoDataFile{
				{Key: "mmdb", Name: "Country.mmdb"}, {Key: "geoip", Name: "GeoIP.dat"},
				{Key: "geosite", Name: "GeoSite.dat"}, {Key: "asn", Name: "ASN.mmdb"},
			}
			before := s.layout(width, height-footerHeight)
			hit := before.controls[len(before.controls)-1]
			s = s.selectTab(3)
			s.selected = len(s.geoFiles) - 1
			after := s.layout(width, height-footerHeight)
			if after.controls[len(after.controls)-1] != hit || hit.y >= min(after.releases[0].y, after.geoBounds.y) {
				t.Fatal("the network settings position depends on list focus")
			}
			rendered := ansi.Strip(s.Render(width, height))
			row := strings.Split(rendered, "\n")[hit.y]
			if !strings.HasSuffix(ansi.Cut(row, hit.x, hit.x+hit.width), "[e]") {
				t.Fatalf("%s width %d: network settings is missing at its fixed position: %q", language, width, row)
			}
			if strings.Count(rendered, "[e]") != 1 {
				t.Fatal("the settings entrance is duplicated")
			}
			wheel := messages.PageMouseScrollMsg{X: hit.x, Y: hit.y, Width: width, Height: height}
			same, cmd := s.Update(wheel)
			if same.tab != s.tab || same.selected != s.selected || cmd != nil {
				t.Fatal("scrolling over the settings entrance moved a list")
			}
			next, _ := s.Update(messages.PageMouseClickMsg{X: hit.x, Y: hit.y, Width: width, Height: height})
			if next.tab != 3 || !next.Editing || next.form != "network" {
				t.Fatal("the settings entrance did not open from the scrolled GEO list")
			}
		}
	}
}
