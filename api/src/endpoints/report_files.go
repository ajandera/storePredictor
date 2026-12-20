package endpoints

import (
	"log"
	"main/utils"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// ReportTTL is how long generated report files stay available for download.
const ReportTTL = time.Hour

// reportFileRe matches names produced by newReportFilename. Only such files are served.
var reportFileRe = regexp.MustCompile(`^[a-f0-9]{32}\.(pdf|xlsx)$`)

// supportedLanguages are languages with report and email templates.
var supportedLanguages = map[string]bool{"en": true, "cz": true, "sk": true, "de": true}

// reportLang returns the requested language when templates exist for it, otherwise "en".
func reportLang(lang string) string {
	if supportedLanguages[lang] {
		return lang
	}
	return "en"
}

// reportsDir returns absolute path of the folder reports are written to.
func reportsDir() string {
	exePath, _ := filepath.Abs("./")
	return filepath.Join(exePath, "temp")
}

// newReportFilename returns an unguessable file name with the given extension
// ("pdf" or "xlsx"). The name works as a short-lived download capability, because
// browsers open report links without the Authorization header.
func newReportFilename(ext string) string {
	return utils.RandomToken(16) + "." + ext
}

// ServeReportFile serves a generated report by its random name.
// Directory listing and any other file in the temp folder are never served.
func ServeReportFile(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	if !reportFileRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(reportsDir(), name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || time.Since(info.ModTime()) > ReportTTL {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="storepredictor_report`+filepath.Ext(name)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path)
}

// CleanupReports deletes generated reports older than ReportTTL.
func CleanupReports() {
	dir := reportsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !reportFileRe.MatchString(e.Name()) && !isLegacyReport(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) <= ReportTTL {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			log.Println("report cleanup:", err)
		}
	}
}

// isLegacyReport matches report names produced by older versions (<store>_report_<date>.<ext>).
func isLegacyReport(name string) bool {
	return strings.Contains(name, "_report_") && (strings.HasSuffix(name, ".pdf") || strings.HasSuffix(name, ".xlsx"))
}

// StartReportCleanup removes expired reports periodically until the process exits.
func StartReportCleanup(interval time.Duration) {
	go func() {
		for {
			CleanupReports()
			time.Sleep(interval)
		}
	}()
}
