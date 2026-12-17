package learningpath

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type NodeType string

const (
	Course        NodeType = "course"
	Phase         NodeType = "phase"
	Level         NodeType = "level"
	Module        NodeType = "module"
	Unit          NodeType = "unit"
	Lesson        NodeType = "lesson"
	Exercise      NodeType = "exercise"
	Revision      NodeType = "revision"
	Assessment    NodeType = "assessment"
	PracticalTask NodeType = "practical_task"
)

const (
	maxTitle            = 200
	maxText             = 2000
	maxEstimatedMinutes = 24 * 60
	maxPosition         = 1_000_000
)

var skillTags = []string{"grammar", "vocabulary", "listening", "speaking", "pronunciation", "reading", "writing", "conversation"}

var (
	ErrNotFound     = errors.New("not found")
	ErrCycle        = errors.New("prerequisites cannot be satisfied")
	ErrPathSelected = errors.New("path is selected by a language")
)

type Path struct {
	ID           string  `json:"id"`
	LanguageCode string  `json:"language_code"`
	Title        string  `json:"title"`
	Description  *string `json:"description"`
	Archived     bool    `json:"archived"`
}

type NewPath struct {
	LanguageCode string  `json:"language_code"`
	Title        string  `json:"title"`
	Description  *string `json:"description"`
}

type PathChange struct {
	Title       httpx.Optional[string] `json:"title"`
	Description httpx.Optional[string] `json:"description"`
	Archived    httpx.Optional[bool]   `json:"archived"`
}

type Node struct {
	ID               string     `json:"id"`
	PathID           string     `json:"path_id"`
	ParentID         *string    `json:"parent_id"`
	Type             NodeType   `json:"node_type"`
	Title            string     `json:"title"`
	Description      *string    `json:"description"`
	Position         int        `json:"position"`
	EstimatedMinutes *int       `json:"estimated_minutes"`
	SourceTitle      *string    `json:"source_title"`
	SourceURL        *string    `json:"source_url"`
	Notes            *string    `json:"notes"`
	SkillTags        []string   `json:"skill_tags"`
	Optional         bool       `json:"optional"`
	Repeatable       bool       `json:"repeatable"`
	Splittable       bool       `json:"splittable"`
	Archived         bool       `json:"archived"`
	CompletedAt      *time.Time `json:"completed_at"`
	PrerequisiteIDs  []string   `json:"prerequisite_ids"`
	Eligible         bool       `json:"eligible"`
	createdAt        time.Time
}

type NewNode struct {
	ParentID         *string  `json:"parent_id"`
	Type             NodeType `json:"node_type"`
	Title            string   `json:"title"`
	Description      *string  `json:"description"`
	Position         *int     `json:"position"`
	EstimatedMinutes *int     `json:"estimated_minutes"`
	SourceTitle      *string  `json:"source_title"`
	SourceURL        *string  `json:"source_url"`
	Notes            *string  `json:"notes"`
	SkillTags        []string `json:"skill_tags"`
	Optional         bool     `json:"optional"`
	Repeatable       *bool    `json:"repeatable"`
	Splittable       bool     `json:"splittable"`
}

type NodeChange struct {
	ParentID         httpx.Optional[string]   `json:"parent_id"`
	Type             httpx.Optional[NodeType] `json:"node_type"`
	Title            httpx.Optional[string]   `json:"title"`
	Description      httpx.Optional[string]   `json:"description"`
	Position         httpx.Optional[int]      `json:"position"`
	EstimatedMinutes httpx.Optional[int]      `json:"estimated_minutes"`
	SourceTitle      httpx.Optional[string]   `json:"source_title"`
	SourceURL        httpx.Optional[string]   `json:"source_url"`
	Notes            httpx.Optional[string]   `json:"notes"`
	SkillTags        httpx.Optional[[]string] `json:"skill_tags"`
	Optional         httpx.Optional[bool]     `json:"optional"`
	Repeatable       httpx.Optional[bool]     `json:"repeatable"`
	Splittable       httpx.Optional[bool]     `json:"splittable"`
	Archived         httpx.Optional[bool]     `json:"archived"`
}

type PrerequisiteInput struct {
	PrerequisiteID string `json:"prerequisite_id"`
}

func (t NodeType) IsGroup() bool {
	return t == Course || t == Phase || t == Level || t == Module || t == Unit
}

func (t NodeType) valid() bool {
	return t.IsGroup() || t == Lesson || t == Exercise || t == Revision || t == Assessment || t == PracticalTask
}

func (n NewPath) validate() (NewPath, error) {
	n.Title = strings.TrimSpace(n.Title)
	n.Description = trimmed(n.Description)
	var errs []httpx.FieldError
	if strings.TrimSpace(n.LanguageCode) == "" {
		errs = append(errs, httpx.NewFieldError("language_code", "Must be a language code."))
	}
	checkText(&errs, "title", &n.Title, maxTitle, false)
	checkText(&errs, "description", n.Description, maxText, true)
	if len(errs) > 0 {
		return NewPath{}, httpx.Invalid(errs...)
	}
	return n, nil
}

func (c PathChange) apply(p Path) (Path, error) {
	if !c.Title.Set && !c.Description.Set && !c.Archived.Set {
		return Path{}, httpx.Invalid(httpx.NewFieldError("body", "Provide at least one field."))
	}
	var errs []httpx.FieldError
	if c.Title.Set {
		if c.Title.Value == nil {
			errs = append(errs, titleError)
		} else {
			title := strings.TrimSpace(*c.Title.Value)
			checkText(&errs, "title", &title, maxTitle, false)
			p.Title = title
		}
	}
	if c.Description.Set {
		p.Description = trimmed(c.Description.Value)
		checkText(&errs, "description", p.Description, maxText, true)
	}
	if c.Archived.Set {
		if c.Archived.Value == nil {
			errs = append(errs, flagError("archived"))
		} else {
			p.Archived = *c.Archived.Value
		}
	}
	if len(errs) > 0 {
		return Path{}, httpx.Invalid(errs...)
	}
	return p, nil
}

func (n NewNode) resolve(appendPosition int) (Node, error) {
	node := Node{
		ParentID: n.ParentID, Type: n.Type, Title: strings.TrimSpace(n.Title), Description: trimmed(n.Description),
		Position: appendPosition, EstimatedMinutes: n.EstimatedMinutes, SourceTitle: trimmed(n.SourceTitle),
		SourceURL: trimmed(n.SourceURL), Notes: trimmed(n.Notes), SkillTags: append([]string{}, n.SkillTags...),
		Optional: n.Optional, Repeatable: n.Type == Revision || n.Type == Assessment, Splittable: n.Splittable,
	}
	if n.Position != nil {
		node.Position = *n.Position
	}
	if n.Repeatable != nil {
		node.Repeatable = *n.Repeatable
	}
	if errs := validateNode(node); len(errs) > 0 {
		return Node{}, httpx.Invalid(errs...)
	}
	return node, nil
}

func (c NodeChange) apply(current Node, appendPosition func(parentID *string) int) (Node, error) {
	if !c.ParentID.Set && !c.Type.Set && !c.Title.Set && !c.Description.Set && !c.Position.Set && !c.EstimatedMinutes.Set &&
		!c.SourceTitle.Set && !c.SourceURL.Set && !c.Notes.Set && !c.SkillTags.Set && !c.Optional.Set && !c.Repeatable.Set &&
		!c.Splittable.Set && !c.Archived.Set {
		return Node{}, httpx.Invalid(httpx.NewFieldError("body", "Provide at least one field."))
	}
	n := current
	var errs []httpx.FieldError
	if c.Type.Set {
		if c.Type.Value != nil && c.Type.Value.valid() && c.Type.Value.IsGroup() == current.Type.IsGroup() {
			n.Type = *c.Type.Value
		} else {
			errs = append(errs, httpx.NewFieldError("node_type", "Must be a node type of the same kind, group or activity."))
		}
	}
	if c.Title.Set {
		if c.Title.Value == nil {
			errs = append(errs, titleError)
		} else {
			n.Title = strings.TrimSpace(*c.Title.Value)
		}
	}
	if c.Description.Set {
		n.Description = trimmed(c.Description.Value)
	}
	if c.ParentID.Set {
		n.ParentID = c.ParentID.Value
		if !samePointer(current.ParentID, n.ParentID) && !c.Position.Set {
			n.Position = appendPosition(n.ParentID)
		}
	}
	if c.Position.Set {
		if c.Position.Value == nil {
			errs = append(errs, positionError)
		} else {
			n.Position = *c.Position.Value
		}
	}
	if c.EstimatedMinutes.Set {
		n.EstimatedMinutes = c.EstimatedMinutes.Value
	}
	if c.SourceTitle.Set {
		n.SourceTitle = trimmed(c.SourceTitle.Value)
	}
	if c.SourceURL.Set {
		n.SourceURL = trimmed(c.SourceURL.Value)
	}
	if c.Notes.Set {
		n.Notes = trimmed(c.Notes.Value)
	}
	if c.SkillTags.Set {
		if c.SkillTags.Value == nil {
			errs = append(errs, httpx.NewFieldError("skill_tags", "Must be a list of skill tags."))
		} else {
			n.SkillTags = append([]string{}, *c.SkillTags.Value...)
		}
	}
	for _, flag := range []struct {
		field string
		in    httpx.Optional[bool]
		out   *bool
	}{{"optional", c.Optional, &n.Optional}, {"repeatable", c.Repeatable, &n.Repeatable}, {"splittable", c.Splittable, &n.Splittable}, {"archived", c.Archived, &n.Archived}} {
		if !flag.in.Set {
			continue
		}
		if flag.in.Value == nil {
			errs = append(errs, flagError(flag.field))
		} else {
			*flag.out = *flag.in.Value
		}
	}
	errs = append(errs, validateNode(n)...)
	if len(errs) > 0 {
		return Node{}, httpx.Invalid(errs...)
	}
	return n, nil
}

var (
	titleError    = httpx.NewFieldError("title", fmt.Sprintf("Must be 1 to %d characters.", maxTitle))
	positionError = httpx.NewFieldError("position", fmt.Sprintf("Must be an integer from 1 to %d.", maxPosition))
)

func flagError(field string) httpx.FieldError {
	return httpx.NewFieldError(field, "Must be true or false.")
}

func validateNode(n Node) []httpx.FieldError {
	var errs []httpx.FieldError
	if !n.Type.valid() {
		errs = append(errs, httpx.NewFieldError("node_type", "Must be a group type or an activity type."))
	}
	checkText(&errs, "title", &n.Title, maxTitle, false)
	checkText(&errs, "description", n.Description, maxText, true)
	if n.Position < 1 || n.Position > maxPosition {
		errs = append(errs, positionError)
	}
	if n.Type.valid() {
		errs = append(errs, validateKind(n)...)
	}
	if n.ParentID != nil && !httpx.IsUUID(*n.ParentID) {
		errs = append(errs, httpx.NewFieldError("parent_id", "Must be a learning node ID or null."))
	}
	return errs
}

func validateKind(n Node) []httpx.FieldError {
	var errs []httpx.FieldError
	if n.Type.IsGroup() {
		for _, f := range []struct {
			field   string
			present bool
		}{
			{"estimated_minutes", n.EstimatedMinutes != nil}, {"source_title", n.SourceTitle != nil}, {"source_url", n.SourceURL != nil},
			{"notes", n.Notes != nil}, {"skill_tags", len(n.SkillTags) > 0}, {"optional", n.Optional},
			{"repeatable", n.Repeatable}, {"splittable", n.Splittable},
		} {
			if f.present {
				errs = append(errs, httpx.NewFieldError(f.field, "Only an activity has this field."))
			}
		}
		return errs
	}
	if n.EstimatedMinutes == nil || *n.EstimatedMinutes < 1 || *n.EstimatedMinutes > maxEstimatedMinutes {
		errs = append(errs, httpx.NewFieldError("estimated_minutes", fmt.Sprintf("Must be an integer from 1 to %d.", maxEstimatedMinutes)))
	}
	checkText(&errs, "source_title", n.SourceTitle, maxTitle, true)
	if n.SourceURL != nil && !validURL(*n.SourceURL) {
		errs = append(errs, httpx.NewFieldError("source_url", fmt.Sprintf("Must be an http or https URL of at most %d characters.", maxText)))
	}
	checkText(&errs, "notes", n.Notes, maxText, true)
	seen := map[string]bool{}
	for _, tag := range n.SkillTags {
		if !slices.Contains(skillTags, tag) || seen[tag] {
			errs = append(errs, httpx.NewFieldError("skill_tags", "Must be unique tags from "+strings.Join(skillTags, ", ")+"."))
			break
		}
		seen[tag] = true
	}
	return errs
}

func checkText(errs *[]httpx.FieldError, field string, value *string, max int, nullable bool) {
	if value == nil {
		return
	}
	if n := utf8.RuneCountInString(*value); n < 1 || n > max {
		message := fmt.Sprintf("Must be 1 to %d characters.", max)
		if nullable {
			message = fmt.Sprintf("Must be 1 to %d characters or null.", max)
		}
		*errs = append(*errs, httpx.NewFieldError(field, message))
	}
}

func trimmed(value *string) *string {
	if value == nil {
		return nil
	}
	return new(strings.TrimSpace(*value))
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= maxText && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func samePointer(a, b *string) bool { return a == b || (a != nil && b != nil && *a == *b) }
