package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/services/tileauth"
)

var nonIDChars = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

type tileRunner struct {
	in         io.Reader
	out        io.Writer
	errOut     io.Writer
	httpClient *http.Client
	openFn     func(string) error
}

func newTileRunner(in io.Reader, out, errOut io.Writer) *tileRunner {
	return &tileRunner{
		in:         in,
		out:        out,
		errOut:     errOut,
		httpClient: services.NewSafeTileHTTPClient(),
		openFn:     openInBrowser,
	}
}

func (tr *tileRunner) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		tr.printTilesHelp()
		return fmt.Errorf("missing tiles subcommand (import, analyze, test, preview)")
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch sub {
	case "import":
		return tr.runImport(ctx, rest)
	case "analyze":
		return tr.runAnalyze(ctx, rest)
	case "test":
		return tr.runTest(ctx, rest)
	case "preview":
		return tr.runPreview(rest)
	case "-h", "--help", "help":
		tr.printTilesHelp()
		return nil
	default:
		tr.printTilesHelp()
		return fmt.Errorf("unknown tiles subcommand %q", sub)
	}
}

func (tr *tileRunner) printTilesHelp() {
	fmt.Fprintln(tr.out, `Usage:
  veracity-maps tiles <subcommand> [flags]

Subcommands:
  import    Analyze URL, validate auth, download tiles, preview, and export .zip
  analyze   Analyze a tile URL and report provider, scheme, format, and auth requirements
  test      Test tile server access with an optional credentials JSON file
  preview   Open an offline HTML preview from an exported .zip file`)
}

func (tr *tileRunner) runAnalyze(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tiles analyze", flag.ContinueOnError)
	fs.SetOutput(tr.errOut)
	rawURL := fs.String("url", "", "Tile URL template")
	if err := fs.Parse(args); err != nil {
		return err
	}

	p := newPrompter(tr.in, tr.out)
	urlVal := strings.TrimSpace(*rawURL)
	if urlVal == "" {
		var err error
		urlVal, err = p.askRequiredString("Enter tile URL")
		if err != nil {
			return err
		}
	}

	fmt.Fprintln(tr.out, "\nAnalyzing URL...")
	analysis, err := tileauth.AnalyzeTileURL(ctx, urlVal, tr.httpClient)
	if err != nil {
		return err
	}

	tr.printAnalysis(analysis)
	return nil
}

func (tr *tileRunner) runTest(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tiles test", flag.ContinueOnError)
	fs.SetOutput(tr.errOut)
	rawURL := fs.String("url", "", "Tile URL template")
	credsPath := fs.String("credentials", "", "Path to credentials JSON file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	p := newPrompter(tr.in, tr.out)
	urlVal := strings.TrimSpace(*rawURL)
	if urlVal == "" {
		var err error
		urlVal, err = p.askRequiredString("Enter tile URL")
		if err != nil {
			return err
		}
	}

	analysis, err := tileauth.AnalyzeTileURL(ctx, urlVal, tr.httpClient)
	if err != nil {
		return err
	}
	tr.printAnalysis(analysis)

	var applied *tileauth.AppliedAuth
	cPath := strings.TrimSpace(*credsPath)
	if analysis.AuthRequired || cPath != "" {
		if cPath == "" {
			cPath, err = p.askRequiredString("Provide credentials JSON file")
			if err != nil {
				return err
			}
		}
		applied, err = tr.loadAndResolveCredentials(ctx, cPath, analysis)
		if err != nil {
			return err
		}
	}

	return tr.verifyAccessAndPrint(ctx, analysis.NormalizedURL, applied)
}

func (tr *tileRunner) runPreview(args []string) error {
	fs := flag.NewFlagSet("tiles preview", flag.ContinueOnError)
	fs.SetOutput(tr.errOut)
	fileFlag := fs.String("file", "", "Path to exported .zip file")
	noOpen := fs.Bool("no-open", false, "Do not launch browser automatically")
	if err := fs.Parse(args); err != nil {
		return err
	}

	p := newPrompter(tr.in, tr.out)
	cachePath := strings.TrimSpace(*fileFlag)
	if cachePath == "" {
		var err error
		cachePath, err = p.askRequiredString("Enter .zip file path")
		if err != nil {
			return err
		}
	}

	indexPath, err := services.ExtractXtraMapCachePreview(cachePath, "")
	if err != nil {
		return err
	}

	fmt.Fprintf(tr.out, "Base layer preview generated:\n%s\n", indexPath)
	if !*noOpen {
		if err := tr.openFn(indexPath); err != nil {
			fmt.Fprintf(tr.out, "Could not open browser automatically (%v). Open the file above manually.\n", err)
		}
	}
	return nil
}

func (tr *tileRunner) runImport(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tiles import", flag.ContinueOnError)
	fs.SetOutput(tr.errOut)
	rawURL := fs.String("url", "", "Tile URL template")
	credsPath := fs.String("credentials", "", "Path to credentials JSON file")
	nameFlag := fs.String("name", "", "Export layer name")
	idFlag := fs.String("id", "", "Export layer ID")
	boundsFlag := fs.String("bounds", "", "Geographic bounds: west,south,east,north")
	minZoomFlag := fs.Int("min-zoom", -1, "Minimum zoom level (0-21)")
	maxZoomFlag := fs.Int("max-zoom", -1, "Maximum zoom level (0-21)")
	workersFlag := fs.Int("workers", 8, "Number of concurrent download workers (1-16)")
	outputFlag := fs.String("output", "", "Output directory or .zip file path")
	previewFlag := fs.Bool("preview", false, "Open preview automatically without prompting")
	yesFlag := fs.Bool("yes", false, "Save output automatically without prompting")
	if err := fs.Parse(args); err != nil {
		return err
	}

	interactive := strings.TrimSpace(*rawURL) == ""
	p := newPrompter(tr.in, tr.out)

	if interactive {
		fmt.Fprintln(tr.out, "========================================")
		fmt.Fprintln(tr.out, "       VERACITY MAPS - TILE IMPORT")
		fmt.Fprintln(tr.out, "========================================")
		fmt.Fprintln(tr.out)
	}

	urlVal := strings.TrimSpace(*rawURL)
	if urlVal == "" {
		var err error
		urlVal, err = p.askRequiredString("Enter tile URL")
		if err != nil {
			return err
		}
	}

	fmt.Fprintln(tr.out, "\nAnalyzing URL...")
	analysis, err := tileauth.AnalyzeTileURL(ctx, urlVal, tr.httpClient)
	if err != nil {
		return err
	}
	tr.printAnalysis(analysis)

	var applied *tileauth.AppliedAuth
	cPath := strings.TrimSpace(*credsPath)
	if analysis.AuthRequired {
		if cPath == "" {
			cPath, err = p.askRequiredString("\nProvide credentials JSON file")
			if err != nil {
				return err
			}
		}
		applied, err = tr.loadAndResolveCredentials(ctx, cPath, analysis)
		if err != nil {
			return err
		}
	} else if cPath != "" {
		applied, err = tr.loadAndResolveCredentials(ctx, cPath, analysis)
		if err != nil {
			return err
		}
	}

	fmt.Fprintln(tr.out, "\nTesting tile server access...")
	if err := tr.verifyAccessAndPrint(ctx, analysis.NormalizedURL, applied); err != nil {
		return err
	}

	exportName := strings.TrimSpace(*nameFlag)
	if exportName == "" {
		if interactive {
			exportName, err = p.askString("\nEnter export name", "custom_base_layer")
			if err != nil {
				return err
			}
		} else {
			exportName = "custom_base_layer"
		}
	}

	exportID := strings.TrimSpace(*idFlag)
	if exportID == "" {
		exportID = sanitizeLayerID(exportName)
	}

	minZoom := *minZoomFlag
	maxZoom := *maxZoomFlag
	if minZoom < 0 || maxZoom < 0 {
		if interactive {
			fmt.Fprintln(tr.out, "\nSelect zoom range:")
			if minZoom < 0 {
				minZoom, err = p.askInt("Minimum zoom", 10, 0, 21)
				if err != nil {
					return err
				}
			}
			if maxZoom < 0 {
				maxZoom, err = p.askInt("Maximum zoom", 12, minZoom, 21)
				if err != nil {
					return err
				}
			}
		} else {
			if minZoom < 0 {
				minZoom = 10
			}
			if maxZoom < 0 {
				maxZoom = 12
			}
		}
	}

	var bounds []float64
	if strings.TrimSpace(*boundsFlag) != "" {
		bounds, err = parseBoundsCSV(*boundsFlag)
		if err != nil {
			return err
		}
	} else if interactive {
		fmt.Fprintln(tr.out, "\nEnter geographic bounds:")
		west, err := p.askFloat("West", -180, 180)
		if err != nil {
			return err
		}
		south, err := p.askFloat("South", -85.05112878, 85.05112878)
		if err != nil {
			return err
		}
		east, err := p.askFloat("East", -180, 180)
		if err != nil {
			return err
		}
		north, err := p.askFloat("North", -85.05112878, 85.05112878)
		if err != nil {
			return err
		}
		bounds = []float64{west, south, east, north}
	} else {
		return fmt.Errorf("--bounds west,south,east,north is required in non-interactive mode")
	}

	sourceType := "xyz"
	if analysis.TileScheme == "TMS" {
		sourceType = "tms"
	}

	tileFormat := "png"
	if analysis.ImageFormat == "PBF" {
		tileFormat = "pbf"
	}

	req := services.TileURLExportRequest{
		SourceType:  sourceType,
		Name:        exportName,
		ID:          exportID,
		URLTemplate: analysis.NormalizedURL,
		Bounds:      bounds,
		MinZoom:     &minZoom,
		MaxZoom:     &maxZoom,
		TileSize:    256,
		TileFormat:  tileFormat,
		Workers:     *workersFlag,
	}

	if err := services.ValidateTileURLExportRequest(req); err != nil {
		return err
	}

	finalOutputPath := resolveOutputCachePath(*outputFlag, exportID)

	if interactive && !*yesFlag {
		if tiles, calcErr := services.CalculateXYZTilesForBounds(bounds, minZoom, maxZoom); calcErr == nil {
			fmt.Fprintf(tr.out, "\nReady to download %d tiles (zoom %d-%d) to %s.\n", len(tiles), minZoom, maxZoom, finalOutputPath)
		}
		confirmDownload, err := p.askYesNo("Start download?", true)
		if err != nil {
			return err
		}
		if !confirmDownload {
			fmt.Fprintln(tr.out, "Download cancelled.")
			return nil
		}
	}

	// Stage export to a temporary .zip first until preview/save confirmation.
	stagedDir, err := os.MkdirTemp("", "veracity-export-*")
	if err != nil {
		return fmt.Errorf("failed to create staging directory: %w", err)
	}
	defer os.RemoveAll(stagedDir)
	stagedPath := filepath.Join(stagedDir, exportID+".zip")

	fmt.Fprintln(tr.out, "\nStarting tile download...")
	lastPct := -1
	written, err := services.ExportTilesToXtraMapCache(ctx, req, stagedPath, services.TileExportOptions{
		Client:     tr.httpClient,
		Auth:       applied,
		MaxRetries: 2,
		OnProgress: func(done, total int) {
			if total <= 0 {
				return
			}
			pct := (done * 100) / total
			if pct != lastPct && (pct%10 == 0 || done == total) {
				lastPct = pct
				fmt.Fprintf(tr.out, "\rDownloading tiles: %d/%d (%d%%)", done, total, pct)
			}
		},
	})
	if err != nil {
		fmt.Fprintln(tr.out)
		return err
	}
	fmt.Fprintf(tr.out, "\nTiles downloaded successfully (%d tiles).\n", written)
	fmt.Fprintln(tr.out, "Generating .zip...")
	fmt.Fprintln(tr.out, "Export completed.")

	previewDir, err := os.MkdirTemp("", "veracity-preview-*")
	if err == nil {
		indexPath, pErr := services.ExtractXtraMapCachePreview(stagedPath, previewDir)
		if pErr == nil {
			fmt.Fprintln(tr.out, "\nBase layer preview generated.")
			openNow := *previewFlag
			if !openNow && interactive {
				openNow, _ = p.askYesNo("Open preview in browser?", true)
			}
			if openNow {
				if err := tr.openFn(indexPath); err != nil {
					fmt.Fprintf(tr.out, "Preview available at: %s\n", indexPath)
				}
			} else {
				fmt.Fprintf(tr.out, "Preview available at: %s\n", indexPath)
			}
		}
	}

	saveNow := *yesFlag || !interactive
	if interactive && !*yesFlag {
		saveNow, err = p.askYesNo("\nSave generated file?", true)
		if err != nil {
			return err
		}
	}

	if !saveNow {
		fmt.Fprintln(tr.out, "Export discarded.")
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(finalOutputPath), 0o755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	if err := copyFileAtomic(stagedPath, finalOutputPath); err != nil {
		return fmt.Errorf("failed to save .zip file: %w", err)
	}

	fmt.Fprintf(tr.out, "\nOutput:\n%s\n", finalOutputPath)
	return nil
}

func (tr *tileRunner) printAnalysis(a *tileauth.AnalysisResult) {
	fmt.Fprintf(tr.out, "\nProvider: %s\n", a.Provider)
	fmt.Fprintf(tr.out, "Tile Scheme: %s\n", a.TileScheme)
	fmt.Fprintf(tr.out, "Image Format: %s\n", a.ImageFormat)
	if a.AuthRequired {
		fmt.Fprintln(tr.out, "Authentication: Required")
		fmt.Fprintf(tr.out, "\nDetected authentication:\n  - %s\n", a.AuthType)
		if len(a.RequiredVariables) > 0 {
			fmt.Fprintln(tr.out, "\nRequired variable:")
			for _, v := range a.RequiredVariables {
				fmt.Fprintf(tr.out, "  - %s\n", v)
			}
		}
	} else {
		fmt.Fprintln(tr.out, "Authentication: Not required (Public)")
	}
	if a.ProbeError != "" {
		fmt.Fprintf(tr.out, "Probe note: %s\n", a.ProbeError)
	}
}

func (tr *tileRunner) loadAndResolveCredentials(ctx context.Context, path string, analysis *tileauth.AnalysisResult) (*tileauth.AppliedAuth, error) {
	fmt.Fprintln(tr.out, "\nValidating credentials...")
	cfg, err := tileauth.LoadCredentialsFile(path)
	if err != nil {
		return nil, err
	}
	applied, err := tileauth.ResolveAuth(ctx, cfg, analysis, tr.httpClient)
	if err != nil {
		return nil, err
	}
	fmt.Fprintln(tr.out, "[PASS] Credentials loaded")
	return applied, nil
}

func (tr *tileRunner) verifyAccessAndPrint(ctx context.Context, normalizedURL string, applied *tileauth.AppliedAuth) error {
	res, err := tileauth.TestTileAccess(ctx, tr.httpClient, normalizedURL, applied)
	if err != nil {
		if res != nil && res.FailureCategory == "not_found" {
			fmt.Fprintln(tr.out, "[WARN] Sample tile 1/0/0 returned HTTP 404 (layer may have regional/sparse coverage).")
			fmt.Fprintln(tr.out, "[PASS] Tile endpoint reachable (no authentication failure detected).")
			return nil
		}
		fmt.Fprintln(tr.out, "\n[FAIL] Authentication unsuccessful")
		fmt.Fprintln(tr.out, "\nPossible causes:")
		fmt.Fprintln(tr.out, "- Invalid API key.")
		fmt.Fprintln(tr.out, "- Expired access token.")
		fmt.Fprintln(tr.out, "- Incorrect client credentials.")
		fmt.Fprintln(tr.out, "- Missing permissions.")
		fmt.Fprintln(tr.out, "- Invalid endpoint.")
		fmt.Fprintln(tr.out, "- Provider restrictions.")
		fmt.Fprintln(tr.out, "\nNo tiles downloaded.")
		return err
	}

	if applied != nil {
		fmt.Fprintln(tr.out, "[PASS] Authentication applied")
	}
	fmt.Fprintln(tr.out, "[PASS] Tile endpoint reachable")
	if res.Width > 0 && res.Height > 0 {
		fmt.Fprintf(tr.out, "[PASS] Valid %s tile received (%dx%d)\n", strings.ToUpper(res.ImageFormat), res.Width, res.Height)
	} else {
		fmt.Fprintf(tr.out, "[PASS] Valid %s tile received\n", strings.ToUpper(res.ImageFormat))
	}
	fmt.Fprintln(tr.out, "\nAccess verified.")
	return nil
}

func sanitizeLayerID(name string) string {
	id := strings.ToLower(strings.TrimSpace(name))
	id = nonIDChars.ReplaceAllString(id, "_")
	id = strings.Trim(id, "_-")
	if id == "" {
		return "custom_base_layer"
	}
	if len(id) > 64 {
		id = id[:64]
	}
	return id
}

func parseBoundsCSV(raw string) ([]float64, error) {
	parts := strings.Split(raw, ",")
	if len(parts) != 4 {
		return nil, fmt.Errorf("bounds must have 4 comma-separated numbers: west,south,east,north")
	}
	out := make([]float64, 4)
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid bound value %q: %w", p, err)
		}
		out[i] = v
	}
	return out, nil
}

func resolveOutputCachePath(outputFlag, id string) string {
	trimmed := strings.TrimSpace(outputFlag)
	if trimmed == "" {
		return filepath.Join("exports", id+".zip")
	}
	if strings.HasSuffix(strings.ToLower(trimmed), ".zip") {
		return trimmed
	}
	return filepath.Join(trimmed, id+".zip")
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
