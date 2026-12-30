package web

import (
	"summavox/internal/ai"
	"summavox/internal/pipeline"
)

// pipelineParams is the job description passed to the background pipeline.
type pipelineParams = pipeline.Params

// Indirections for side-effecting dependencies. Production code always uses
// the real implementations; tests swap these to observe calls without
// touching ffmpeg, whisper or the DeepSeek API.
var (
	startPipeline     = pipeline.Start
	lookupYouTube     = pipeline.LookupYouTubeMeta
	generateSubtitles = pipeline.GenerateSubtitles
	summarizeVideo    = ai.Summarize
	generateVideoTags = ai.GenerateTags
	askVideo          = ai.Ask
)
