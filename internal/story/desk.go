package story

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"showmethestory/internal/config"
	"showmethestory/internal/llm"
	"slices"
	"strings"
)

type StoryDesk struct {
	Revision int        `json:"revision"`
	Parts    []DeskPart `json:"parts"`
}
type DeskDraft struct {
	Title   string   `json:"title"`
	Beats   string   `json:"beats"`
	Focus   string   `json:"focus"`
	Remarks []string `json:"remarks,omitempty"`
}
type DeskVersion struct {
	SettingSuggestions []DeskSettingSuggestion `json:"setting_suggestions,omitempty"`
	Title              string                  `json:"title,omitempty"`
	Source             DeskDraft               `json:"source"`
	Context            string                  `json:"context,omitempty"`
	Lines              []string                `json:"lines"`
	Instructions       []string                `json:"instructions,omitempty"`
}
type DeskPart struct {
	Deleted          bool `json:"deleted,omitempty"`
	PreviouslyLinked bool `json:"previously_linked,omitempty"`
	DeskDraft
	Versions []DeskVersion `json:"versions"`
}
type DeskRequest struct {
	Suggestion        int       `json:"suggestion"`
	SettingValue      *string   `json:"setting_value"`
	Project           string    `json:"project"`
	Action            string    `json:"action"`
	Revision          int       `json:"revision"`
	Part              int       `json:"part"`
	Version           int       `json:"version"`
	Mode              string    `json:"mode"`
	Beat              int       `json:"beat"` // zero means whole outline
	Comment           string    `json:"comment"`
	Direction         string    `json:"direction"`
	PreviousDirection string    `json:"previous_direction"`
	Lines             []string  `json:"lines"`
	Instructions      []string  `json:"instructions"`
	Draft             DeskDraft `json:"draft"`
}
type DeskPrompt struct {
	System string `json:"system"`
	User   string `json:"user"`
}

func deskBeats(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if v := strings.TrimSpace(line); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func deskTextAt(values []string, index int) string {
	if index >= 0 && index < len(values) {
		return values[index]
	}
	return ""
}

func sameDeskDraft(a, b DeskDraft) bool {
	return a.Title == b.Title && a.Beats == b.Beats && a.Focus == b.Focus && slices.Equal(a.Remarks, b.Remarks)
}

func chapterHasProse(ch ChapterState) bool {
	return strings.TrimSpace(ch.Content) != "" || ch.WordCount > 0 || ch.Status != StatusPending
}

func renumberTrailingPendingChapters(p *Progress) bool {
	changed := false
	lastNonPending := -1
	for i, ch := range p.Chapters {
		if chapterHasProse(ch) {
			lastNonPending = i
		}
	}
	nextNum := 1
	if lastNonPending >= 0 {
		nextNum = p.Chapters[lastNonPending].Num + 1
	}
	for i := lastNonPending + 1; i < len(p.Chapters); i++ {
		if p.Chapters[i].Num != nextNum {
			p.Chapters[i].Num = nextNum
			changed = true
		}
		nextNum++
	}
	if len(p.Chapters) == 0 {
		if p.CurrentChapterIndex != 0 {
			p.CurrentChapterIndex = 0
			changed = true
		}
	} else if p.CurrentChapterIndex < 0 {
		p.CurrentChapterIndex = 0
		changed = true
	} else if p.CurrentChapterIndex >= len(p.Chapters) {
		p.CurrentChapterIndex = len(p.Chapters) - 1
		changed = true
	}
	return changed
}

func removeUnstartedDeskChapter(p *Progress, partNumber int) bool {
	kept := make([]ChapterState, 0, len(p.Chapters))
	removed := false
	for _, ch := range p.Chapters {
		if ch.DeskPart == partNumber && !chapterHasProse(ch) {
			removed = true
			continue
		}
		kept = append(kept, ch)
	}
	if !removed {
		return false
	}
	p.Chapters = kept
	if partNumber >= 1 && partNumber <= len(p.Desk.Parts) {
		p.Desk.Parts[partNumber-1].PreviouslyLinked = false
	}
	renumberTrailingPendingChapters(p)
	return true
}

func pruneDeletedPendingChapters(p *Progress) bool {
	kept := make([]ChapterState, 0, len(p.Chapters))
	removed := false
	for _, ch := range p.Chapters {
		if ch.DeskPart > 0 && ch.DeskPart <= len(p.Desk.Parts) && p.Desk.Parts[ch.DeskPart-1].Deleted && !chapterHasProse(ch) {
			p.Desk.Parts[ch.DeskPart-1].PreviouslyLinked = false
			removed = true
			continue
		}
		kept = append(kept, ch)
	}
	if !removed {
		return false
	}
	p.Chapters = kept
	renumberTrailingPendingChapters(p)
	return true
}

// Populate missing links and preserve externally edited chapter outlines in history.
func syncDesk(p *Progress) bool {
	changed := pruneDeletedPendingChapters(p)
	for i := range p.Chapters {
		ch := &p.Chapters[i]
		if ch.Inherited {
			continue
		}
		if ch.DeskPart < 1 || ch.DeskPart > len(p.Desk.Parts) {
			p.Desk.Parts = append(p.Desk.Parts, DeskPart{DeskDraft: DeskDraft{Title: ch.Title}})
			ch.DeskPart = len(p.Desk.Parts)
			changed = true
		}
		part := &p.Desk.Parts[ch.DeskPart-1]
		part.PreviouslyLinked = true
		if ch.DeskVersion == 0 && ch.Outline == "" {
			continue
		}
		if ch.DeskVersion > 0 && ch.DeskVersion <= len(part.Versions) && strings.Join(part.Versions[ch.DeskVersion-1].Lines, "\n\n") == ch.Outline {
			continue
		}
		part.Versions = append(slices.Clone(part.Versions), DeskVersion{Title: ch.Title, Lines: []string{ch.Outline}, Source: part.DeskDraft})
		ch.DeskVersion = len(part.Versions)
		changed = true
	}
	return changed
}
func deskContext(cfg *config.Config, p *Progress, settings *ProjectSettings, draft DeskDraft) string {
	refs, _ := retrieveSettings(settings, draft.Beats+"\n"+draft.Focus+"\n"+strings.Join(draft.Remarks, "\n"), settingsContextRunes)
	b, _ := json.Marshal([]any{cfg.Language, cfg.Story, p.CorePrompt, p.LongTermDirection, refs})
	return string(b)
}

func deskPrompt(cfg *config.Config, state *Progress, settings *ProjectSettings, skills []Skill, part DeskPart, req DeskRequest) (DeskPrompt, int, error) {
	beats := deskBeats(part.Beats)
	scope := SkillScopeOutlineGenerate
	instructions := "Write a chapter outline in English. Expand each supplied beat into complete sentences, in order. Give more space to the author's focus. Begin at the first beat and stop at the last. Only brief introductions, endings and transitions are allowed. Never invent a preceding or following scene. Aim for 50–100 English words per beat. Return JSON with a title string and a lines array containing one string per requested beat. Suggest a short chapter title based on the beats. Preserve the supplied part title when present."
	if cfg.Language != "en" {
		instructions = "用中文按顺序将每个节拍扩写为完整的章纲句子，优先照顾作者重点。以首个节拍开始、末个节拍结束，只允许简短过渡，不添加前后场景。每个节拍默认50至100字。返回 JSON，包含简短的 title 和每个节拍一个字符串的 lines 数组。保留作者已填写的分部标题。"
	}
	history := *state
	history.Chapters = nil
	for _, ch := range state.Chapters {
		if ch.DeskPart == req.Part {
			break
		}
		history.Chapters = append(history.Chapters, ch)
	}
	query := part.Beats + "\n" + part.Focus + "\n" + strings.Join(part.Remarks, "\n")
	refs, _ := retrieveSettings(settings, query, settingsContextRunes)
	data := map[string]any{"title": state.Title, "premise": state.CorePrompt, "story": cfg.Story, "long_term_direction": state.LongTermDirection, "part": part.Title, "author_beats": beats, "focus": part.Focus, "previous_chapters": BuildPlanningHistory(&history, query, cfg.Language), "related_settings": refs}
	data["beat_remarks"] = part.Remarks
	if cfg.Language == "en" {
		instructions += " Beat numbers start at 1. The beat_remarks array aligns with author_beats. Keep story events in lines and return a separate instructions array with one string per returned line, in the same order. Convert author remarks into prose-writing instructions for pacing, viewpoint, diction, dialogue, or other treatment. Preserve explicit word counts, proportions, and local POV exceptions. Use an empty string when there is no guidance. Do not invent requirements."
	} else {
		instructions += " 节拍从1编号。beat_remarks与author_beats逐项对应。情节写入lines，另返回逐项对应的instructions字符串数组，包含篇幅、视角、措辞、对话等正文写法。保留明确的字数、比例和局部视角要求。无指示时用空字符串，不编造要求。"
	}
	count := len(beats)
	if req.Mode == "update" {
		if req.Version < 1 || req.Version > len(part.Versions) {
			return DeskPrompt{}, 0, errors.New("Select the outline to update")
		}
		old := part.Versions[req.Version-1]
		if sameDeskDraft(old.Source, part.DeskDraft) && (old.Context == "" || old.Context == deskContext(cfg, state, settings, part.DeskDraft)) {
			return DeskPrompt{}, 0, errors.New("The draft has not changed")
		}
		data["previous_beat_remarks"] = old.Source.Remarks
		data["previous_writing_instructions"] = old.Instructions
		data["previous_author_beats"] = deskBeats(old.Source.Beats)
		data["previous_focus"] = old.Source.Focus
		data["previous_outline"] = old.Lines
		if old.Context != "" {
			data["previous_story_context"] = json.RawMessage(old.Context)
		}
		if cfg.Language == "en" {
			instructions += " Compare the previous and current inputs. Make only necessary changes."
		} else {
			instructions += " 比较新旧输入，只作必要修改。"
		}
	}
	if req.Comment != "" {
		scope = SkillScopeOutlineRevise
		if req.Version < 1 || req.Version > len(part.Versions) {
			return DeskPrompt{}, 0, errors.New("Select an outline version")
		}
		lines := part.Versions[req.Version-1].Lines
		if req.Beat < 0 || req.Beat > len(lines) {
			return DeskPrompt{}, 0, errors.New("Invalid beat")
		}
		data["current_writing_instructions"] = part.Versions[req.Version-1].Instructions
		data["current_outline"] = lines
		data["current_outline_title"] = part.Versions[req.Version-1].Title
		data["revision_request"] = req.Comment
		count = len(lines)
		if req.Beat > 0 {
			data["revise_only_beat_number"] = req.Beat
			count = 1
		}
	}
	if count == 0 {
		return DeskPrompt{}, 0, errors.New("Add a beat first")
	}
	data["required_output_lines"] = count
	system := instructions + deskSettingInstructions(cfg.Language)
	if req.Comment != "" && req.Beat > 0 {
		if cfg.Language == "en" {
			system += " Return one outline line and one writing instruction for the selected beat in the JSON."
		} else {
			system += " JSON只包含选中节拍的大纲与写作指示。"
		}
	}
	if addon := FormatSkillsContent(ResolveSkills(skills, cfg.SkillConfig, scope, cfg.Language)); addon != "" {
		system += "\n\n## Active user skills\n\n" + addon
	}
	body, err := json.MarshalIndent(data, "", "  ")
	return DeskPrompt{system, string(body)}, count, err
}

var ErrDeskChanged = errors.New("The project changed. Reload the desk before saving.")

func adoptDeskOutline(next *Progress, partNumber, version int) error {
	part := &next.Desk.Parts[partNumber-1]
	if part.Deleted {
		return errors.New("Restore this chapter before using its outline")
	}
	if version < 1 || version > len(part.Versions) {
		return errors.New("Outline unavailable")
	}
	idx := slices.IndexFunc(next.Chapters, func(c ChapterState) bool { return c.DeskPart == partNumber })
	if idx < 0 {
		for _, ch := range next.Chapters {
			if ch.DeskPart > partNumber {
				return errors.New("An earlier part cannot be appended after a later chapter")
			}
		}
		num := 1
		for _, ch := range next.Chapters {
			num = max(num, ch.Num+1)
		}
		// Reserve chapter slots for earlier active parts so outlines can be generated out of order.
		linked := make(map[int]bool, len(next.Chapters))
		for _, ch := range next.Chapters {
			linked[ch.DeskPart] = true
		}
		for n := 1; n <= partNumber; n++ {
			previous := &next.Desk.Parts[n-1]
			if linked[n] || n < partNumber && (previous.PreviouslyLinked || previous.Deleted) {
				continue
			}
			next.Chapters = append(next.Chapters, ChapterState{Num: num, Title: previous.Title, Status: StatusPending, DeskPart: n})
			num++
		}
		idx = len(next.Chapters) - 1
	}
	part.PreviouslyLinked = true
	ch := &next.Chapters[idx]
	v := part.Versions[version-1]
	if ch.Content != "" && ch.DeskProseVersion == 0 {
		ch.DeskProseVersion = ch.DeskVersion
	}
	ch.DeskEarlierProse = ch.Content != "" && ch.DeskProseVersion != version
	ch.DeskVersion = version
	ch.Outline = strings.Join(v.Lines, "\n\n")
	if title := preferUserValue(v.Source.Title, v.Title); title != "" {
		ch.Title = title
	}
	if ch.Title == "" {
		ch.Title = fmt.Sprintf("Chapter %d", ch.Num)
	}
	next.Phase = "writing"
	return nil
}

func RunDesk(ctx context.Context, path string, state *Progress, cfg *config.Config, settings *ProjectSettings, skills []Skill, model *config.APIConfig, req DeskRequest) (any, error) {
	next := *state
	next.Chapters = slices.Clone(state.Chapters)
	next.Desk.Parts = slices.Clone(state.Desk.Parts)
	changed := syncDesk(&next)
	if req.Action != "open" && req.Action != "direction" && (req.Revision != state.Desk.Revision || changed) {
		return nil, ErrDeskChanged
	}
	if req.Action == "open" && len(next.Desk.Parts) == 0 {
		next.Desk.Parts = []DeskPart{{}}
		changed = true
	}
	switch req.Action {
	case "open":
	case "add":
		next.Desk.Parts = append(next.Desk.Parts, DeskPart{})
		changed = true
	case "direction":
		if req.PreviousDirection != next.LongTermDirection {
			return nil, ErrDeskChanged
		}
		next.LongTermDirection = req.Direction
		changed = true
	default:
		if req.Part < 1 || req.Part > len(next.Desk.Parts) {
			return nil, errors.New("Select a part")
		}
		part := &next.Desk.Parts[req.Part-1]
		if part.Deleted && req.Action != "restore" {
			return nil, errors.New("Restore this chapter before editing it")
		}
		switch req.Action {
		case "delete":
			for _, ch := range next.Chapters {
				if ch.DeskPart == req.Part && chapterHasProse(ch) {
					return nil, errors.New("This chapter already has prose in Writing. Delete its prose in Writing before deleting the outline.")
				}
			}
			part.Deleted = true
			removeUnstartedDeskChapter(&next, req.Part)
			changed = true
		case "restore":
			if !part.Deleted {
				return nil, errors.New("This chapter is already in Story Desk")
			}
			part.Deleted = false
			changed = true
		case "apply_setting", "dismiss_setting", "undo_setting":
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := decideDeskSetting(path, &next, settings, *part, req); err != nil {
				return nil, err
			}
		case "manual_outline":
			if req.Version < 1 || req.Version > len(part.Versions) {
				return nil, errors.New("Select an outline version")
			}
			updated := part.Versions[req.Version-1]
			if req.Lines == nil && req.Instructions == nil && strings.TrimSpace(req.Comment) != "" {
				req.Lines = strings.Split(strings.TrimSpace(req.Comment), "\n\n")
				req.Instructions = make([]string, len(req.Lines))
				if len(req.Lines) == len(updated.Lines) {
					copy(req.Instructions, updated.Instructions)
				}
			}
			if len(req.Lines) != len(updated.Lines) || len(req.Instructions) != len(updated.Lines) {
				return nil, errors.New("Each beat needs an outline and a writing instruction field")
			}
			for _, line := range req.Lines {
				if strings.TrimSpace(line) == "" {
					return nil, errors.New("Add outline text for each beat")
				}
			}
			updated.SettingSuggestions = nil
			updated.Lines = req.Lines
			updated.Instructions = req.Instructions
			part.Versions = append(slices.Clone(part.Versions), updated)
			changed = true
		case "save":
			part.DeskDraft = req.Draft
			changed = true
		case "use":
			if err := adoptDeskOutline(&next, req.Part, req.Version); err != nil {
				return nil, err
			}
			changed = true
		case "preview", "generate":
			input := *part
			if req.Comment != "" && req.Version > 0 && req.Version <= len(part.Versions) {
				input.DeskDraft = part.Versions[req.Version-1].Source
			}
			prompt, count, err := deskPrompt(cfg, &next, settings, skills, input, req)
			if err != nil {
				return nil, err
			}
			if req.Action == "preview" {
				return prompt, nil
			}
			raw, err := llm.CallAPI(ctx, model, prompt.System, prompt.User)
			if err != nil {
				return nil, err
			}
			var reply struct {
				Title              string          `json:"title"`
				Lines              []string        `json:"lines"`
				Instructions       []string        `json:"instructions"`
				SettingSuggestions json.RawMessage `json:"setting_suggestions"`
			}
			if err := json.Unmarshal([]byte(cleanJSONResponse(raw)), &reply); err != nil || len(reply.Lines) != count {
				return nil, errors.New("Model returned an incomplete outline. Your draft and earlier versions are saved.")
			}
			for i, line := range reply.Lines {
				reply.Lines[i] = strings.TrimSpace(line)
				if reply.Lines[i] == "" {
					return nil, errors.New("Model returned an empty beat")
				}
			}
			guidance := make([]string, count)
			for i := range guidance {
				guidance[i] = strings.TrimSpace(deskTextAt(reply.Instructions, i))
				sourceIndex := i
				if req.Comment != "" && req.Beat > 0 {
					sourceIndex = req.Beat - 1
				}
				if guidance[i] == "" {
					guidance[i] = deskTextAt(input.Remarks, sourceIndex)
				}
			}
			if req.Mode == "update" {
				old := part.Versions[req.Version-1]
				previous, current := deskBeats(old.Source.Beats), deskBeats(input.Beats)
				if len(previous) == len(old.Lines) && old.Source.Focus == input.Focus && (old.Context == "" || old.Context == deskContext(cfg, &next, settings, input.DeskDraft)) {
					for i, j := range unchangedBeats(previous, current) {
						if deskTextAt(old.Source.Remarks, j) == deskTextAt(input.Remarks, i) {
							reply.Lines[i] = old.Lines[j]
							if prior := deskTextAt(old.Instructions, j); prior != "" {
								guidance[i] = prior
							}
						}
					}
				}
			}
			if req.Comment != "" && req.Beat > 0 {
				lines := slices.Clone(part.Versions[req.Version-1].Lines)
				lines[req.Beat-1] = reply.Lines[0]
				reply.Lines = lines
				previous := make([]string, len(lines))
				copy(previous, part.Versions[req.Version-1].Instructions)
				previous[req.Beat-1] = guidance[0]
				guidance = previous
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			title := preferUserValue(input.Title, strings.TrimSpace(reply.Title))
			if req.Comment != "" && req.Beat > 0 {
				title = preferUserValue(input.Title, part.Versions[req.Version-1].Title)
			}
			// A legacy model may return only lines, so derive a usable title from the first beat.
			if title == "" {
				seed := reply.Lines[0]
				if beats := deskBeats(input.Beats); len(beats) > 0 {
					seed = beats[0]
				}
				words := strings.Fields(seed)
				title = strings.TrimRight(truncateRunes(strings.Join(words[:min(8, len(words))], " "), 60), ".。!?！？")
			}
			part.Versions = append(slices.Clone(part.Versions), DeskVersion{Title: title, Source: input.DeskDraft, Context: deskContext(cfg, &next, settings, input.DeskDraft), Lines: reply.Lines, Instructions: guidance, SettingSuggestions: deskSuggestions(settings, input.DeskDraft, reply.Lines, reply.SettingSuggestions, req.Beat)})
			changed = true
		default:
			return nil, errors.New("Unknown desk action")
		}
		if req.Action == "generate" || req.Action == "manual_outline" {
			if err := adoptDeskOutline(&next, req.Part, len(part.Versions)); err != nil {
				return nil, err
			}
		}
	}
	if changed {
		next.Desk.Revision++
		if err := SaveProgress(path, &next); err != nil {
			return nil, err
		}
		*state = next
	}
	contexts := make([]string, len(next.Desk.Parts))
	for i, p := range next.Desk.Parts {
		contexts[i] = deskContext(cfg, &next, settings, p.DeskDraft)
	}
	view := ProgressView(&next)
	result := map[string]any{"desk": next.Desk, "chapters": view.Chapters, "direction": next.LongTermDirection, "contexts": contexts, "setting_decisions": deskSettingDecisions(settings)}
	if req.Action == "use" || req.Action == "generate" || req.Action == "manual_outline" || req.Action == "delete" || (req.Action == "open" && changed) {
		result["progress"] = view
	}
	return result, nil
}

// Match equal beats in reading order, keeping duplicate beats deterministic.
func unchangedBeats(old, current []string) map[int]int {
	matches := map[int]int{}
	counts := map[string][]int{}
	for i, text := range old {
		counts[text] = append(counts[text], i)
	}
	for i, text := range current {
		if positions := counts[text]; len(positions) > 0 {
			matches[i] = positions[0]
			counts[text] = positions[1:]
		}
	}
	return matches
}
