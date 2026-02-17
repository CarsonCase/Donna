package llm

import "context"

// Provider abstracts LLM calls so the backend can be swapped.
type Provider interface {
	// ProcessFocus sends a focus prompt + its data to the LLM and returns the response.
	// The implementation should enable web search tooling if available.
	ProcessFocus(ctx context.Context, focusPrompt string, data string, model string) (string, error)

	// SynthesizeReport takes all focus responses + previous reports and produces the final report.
	SynthesizeReport(ctx context.Context, focusResponses []string, previousReports []string, synthesisPrompt string, model string) (string, error)
}
