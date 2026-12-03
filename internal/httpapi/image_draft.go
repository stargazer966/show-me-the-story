package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"showmethestory/internal/llm"
	"strings"
)

func (h *Handlers) imageDraft(w http.ResponseWriter, r *http.Request) {
	if !h.ensureProject(w, r) || h.rejectIfTaskRunning(w, r) {
		return
	}
	const limit = 8 << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+(64<<10))
	file, _, err := r.FormFile("image")
	if err != nil {
		h.writeErrorReq(w, r, 400, "invalid_request", err.Error())
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit {
		h.writeErrorReq(w, r, 400, "invalid_request", "Image exceeds 8 MiB")
		return
	}
	mime := http.DetectContentType(data)
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		h.writeErrorReq(w, r, 400, "invalid_request", "Choose a PNG, JPEG or WebP image")
		return
	}
	cfg := *h.apiCfg
	if cfg.VisionURL != "" {
		cfg.BaseURL = cfg.VisionURL
		cfg.APIKey = cfg.VisionKey
		cfg.URLStrict = false
	} else if cfg.VisionKey != "" {
		cfg.APIKey = cfg.VisionKey
	}
	if cfg.VisionModel != "" {
		cfg.Model = cfg.VisionModel
	}
	if cfg.Model == "" || cfg.BaseURL == "" {
		h.writeErrorReq(w, r, 400, "invalid_request", "Configure a vision model and endpoint")
		return
	}
	cfg.MaxTokens = 1500
	mode := strings.TrimSpace(r.FormValue("mode"))
	var prompt string
	switch mode {
	case "character":
		prompt = "Analyze the character in this single image in English. Describe physical features, hair, eyes, build, expression, clothing, and accessories concisely for novel prose in appearance, and suggest a fictional name in character_name. The name is a creative suggestion and must never claim or infer the identity of the person shown. Return a JSON object with string fields character_name, appearance, location_name and scenery. Use empty strings for location_name and scenery. Describe only visible details. Use empty strings for character_name and appearance if there is no character."
	case "scene":
		prompt = "Analyze the setting and scenery in this single image in English. Describe atmosphere, architecture, lighting, weather, and notable objects concisely in scenery, and suggest a short location_name. Ignore plain/studio backdrops or transparency grids (use empty strings if no real setting is visible). Return a JSON object with string fields character_name, appearance, location_name and scenery. Use empty strings for character_name and appearance. Describe only visible details."
	default:
		mode = "both"
		prompt = "Analyze this single image in English. If a character is visible, describe physical features, hair, eyes, build, expression, clothing, and accessories concisely for novel prose in appearance and suggest a fictional name in character_name (a creative suggestion that must never claim or infer the person's identity); otherwise use empty strings for character_name and appearance. If a real environment or setting is visible (distinguishing real scenery from a plain/studio backdrop or transparency grid), describe it in location_name and scenery; otherwise use empty strings for location_name and scenery. Return a JSON object with string fields character_name, appearance, location_name and scenery. Describe only visible details."
	}
	if h.cfg.Language == "zh" {
		prompt += " Write the field values in Chinese."
	}
	if !h.tryStartTask() {
		h.writeErrorReq(w, r, 409, "task_running_wait")
		return
	}
	defer h.endTask()
	h.logger.TaskStart("image_draft")
	taskOK := false
	defer func() { h.logger.TaskEnd("image_draft", taskOK) }()
	h.logger.StageKey("stage.image.analyzing")
	ctx, cancel := context.WithCancel(h.taskCtx)
	stop := context.AfterFunc(r.Context(), cancel)
	defer stop()
	defer cancel()
	res, err := llm.CallAPIMessagesSync(ctx, &cfg, []llm.Message{{Role: "user", Content: prompt, ImageURL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}})
	if err != nil {
		h.writeErrorReq(w, r, 502, "invalid_request", "Vision request failed. Check the endpoint, model, API key and image support.")
		return
	}
	var out struct {
		Name       string `json:"character_name"`
		Appearance string `json:"appearance"`
		Location   string `json:"location_name"`
		Scenery    string `json:"scenery"`
	}
	if res.FinishReason == "length" || json.Unmarshal([]byte(llm.ExtractJSON(res.Content)), &out) != nil || strings.TrimSpace(out.Appearance+out.Scenery) == "" {
		h.writeErrorReq(w, r, 502, "invalid_request", "The model returned an incomplete image description")
		return
	}
	if mode == "character" {
		out.Location = ""
		out.Scenery = ""
	} else if mode == "scene" {
		out.Name = ""
		out.Appearance = ""
	}
	out.Name = strings.TrimSpace(out.Name)
	if strings.TrimSpace(out.Appearance) == "" {
		out.Name = ""
	}
	out.Location = strings.TrimSpace(out.Location)
	if strings.TrimSpace(out.Scenery) == "" {
		out.Location = ""
	}
	taskOK = true
	h.writeJSON(w, 200, out)
}
