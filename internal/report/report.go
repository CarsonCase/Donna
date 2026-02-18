package report

import (
	"context"
	"fmt"
	"log"
	"strings"

	"donna/internal/config"
	"donna/internal/db"
	"donna/internal/llm"
	"donna/internal/modules"
)

type Generator struct {
	cfg        *config.AppConfig
	db         *db.DB
	llm        llm.Provider
	modules    *modules.Manager
	focusStore *config.FocusStore
}

func NewGenerator(cfg *config.AppConfig, database *db.DB, provider llm.Provider, mgr *modules.Manager, store *config.FocusStore) *Generator {
	return &Generator{
		cfg:        cfg,
		db:         database,
		llm:        provider,
		modules:    mgr,
		focusStore: store,
	}
}

// Generate runs the full report pipeline and returns (reportMD, rawDataMD, error).
func (g *Generator) Generate(ctx context.Context) (string, string, error) {
	prompts := g.focusStore.GetAll()
	if len(prompts) == 0 {
		return "", "", fmt.Errorf("no focus prompts configured")
	}

	// Get new push module data
	pushData, err := g.db.GetNewModuleData()
	if err != nil {
		log.Printf("[report] error fetching push data: %v", err)
	}

	var pushDataStr string
	if len(pushData) > 0 {
		var sb strings.Builder
		sb.WriteString("--- Push Module Data ---\n")
		for _, d := range pushData {
			fmt.Fprintf(&sb, "[%s @ %s]\n%s\n\n", d.ModuleName, d.Timestamp.Format("2006-01-02 15:04"), d.Data)
		}
		pushDataStr = sb.String()
	}

	// Process each focus prompt
	focusResponses := make(map[int]string)
	var allResponses []string
	var rawParts []string

	for _, fp := range prompts {
		log.Printf("[report] processing focus %d", fp.ID)

		// Collect pull module data
		var dataParts []string
		for _, call := range fp.ModuleCalls {
			output, err := g.modules.ExecPull(ctx, call)
			if err != nil {
				log.Printf("[report] module call %q failed: %v", call, err)
				dataParts = append(dataParts, fmt.Sprintf("[Module %s: error - %v]", call, err))
			} else {
				dataParts = append(dataParts, output)
			}
		}

		// Append push data
		if pushDataStr != "" {
			dataParts = append(dataParts, pushDataStr)
		}

		data := strings.Join(dataParts, "\n")

		// Pick model
		model := fp.Model
		if model == "" {
			model = g.cfg.Config.DefaultModel
		}

		// Send to LLM
		response, err := g.llm.ProcessFocus(ctx, fp.Prompt, data, model)
		if err != nil {
			log.Printf("[report] LLM error for focus %d: %v", fp.ID, err)
			response = fmt.Sprintf("Error processing this focus: %v", err)
		}

		focusResponses[fp.ID] = response
		allResponses = append(allResponses, response)

		rawParts = append(rawParts, fmt.Sprintf("## Focus %d\n\n**Prompt:** %s\n\n**Data:**\n%s\n\n**Response:**\n%s",
			fp.ID, fp.Prompt, data, response))
	}

	rawDataMD := strings.Join(rawParts, "\n\n---\n\n")

	// Get previous reports for context
	prevReports, err := g.db.GetLastNReports(g.cfg.Config.LastNReports)
	if err != nil {
		log.Printf("[report] error fetching previous reports: %v", err)
	}

	var prevReportTexts []string
	for _, r := range prevReports {
		header := fmt.Sprintf("[Report from %s]\n", r.Timestamp.Format("Mon Jan 2, 2006 3:04 PM"))
		prevReportTexts = append(prevReportTexts, header+r.ReportMD)
	}

	// Synthesize final report
	reportMD, err := g.llm.SynthesizeReport(
		ctx,
		allResponses,
		prevReportTexts,
		g.cfg.Config.SynthesisPrompt,
		g.cfg.Config.DefaultModel,
	)
	if err != nil {
		return "", rawDataMD, fmt.Errorf("synthesis failed: %w", err)
	}

	// Save to DB
	if _, err := g.db.InsertReport(reportMD, rawDataMD, focusResponses); err != nil {
		log.Printf("[report] error saving report: %v", err)
	}

	return reportMD, rawDataMD, nil
}
