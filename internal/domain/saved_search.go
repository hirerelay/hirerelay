// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// KeywordMatch tells how many keywords of a search a job must contain.
type KeywordMatch string

const (
	MatchAny KeywordMatch = "any"
	MatchAll KeywordMatch = "all"
)

var (
	ErrUnknownKeywordMatch = errors.New("unknown keyword match")
	ErrNoSearchName        = errors.New("give the name of the search")
	ErrNoConditions        = errors.New(
		"give at least one condition: titles, keywords, exclusions, locations, workplaces, seniority, " +
			"relocation or posted within")
	ErrInvalidPostedWithin = errors.New("give the number of days, such as 14 or 14d")
)

var keywordMatches = []KeywordMatch{MatchAny, MatchAll}

var searchWorkplaces = []Workplace{WorkplaceRemote, WorkplaceHybrid, WorkplaceOnsite}

var relocationPhrases = []string{
	"relocation", "relocate", "relocating", "sponsorship", "visa support", "sponsor visas", "sponsor your visa",
}

var accentFolds = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ā", "a", "ă", "a", "ą", "a",
	"ç", "c", "ć", "c", "č", "c", "ď", "d", "đ", "d",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ė", "e", "ę", "e", "ě", "e", "ğ", "g",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ī", "i", "į", "i", "ı", "i",
	"ł", "l", "ľ", "l", "ĺ", "l", "ñ", "n", "ń", "n", "ň", "n",
	"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ō", "o", "ő", "o",
	"ŕ", "r", "ř", "r", "ś", "s", "š", "s", "ş", "s", "ș", "s", "ť", "t", "ţ", "t", "ț", "t",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ū", "u", "ů", "u", "ű", "u", "ų", "u",
	"ý", "y", "ÿ", "y", "ź", "z", "ż", "z", "ž", "z", "ß", "ss", "æ", "ae", "œ", "oe",
)

func KeywordMatches() []KeywordMatch {
	return slices.Clone(keywordMatches)
}

func ParseKeywordMatch(s string) (KeywordMatch, error) {
	match := KeywordMatch(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(keywordMatches, match) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownKeywordMatch, s, joinStrings(keywordMatches))
	}

	return match, nil
}

// ParsePostedWithin reads a number of days, such as "14" or "14d". An empty text gives 0, which sets no limit.
func ParsePostedWithin(s string) (int, error) {
	text := strings.ToLower(strings.TrimSpace(s))
	if text == "" {
		return 0, nil
	}

	days, err := strconv.Atoi(strings.TrimSuffix(text, "d"))
	if err != nil || days < 0 {
		return 0, fmt.Errorf("%w, not %q", ErrInvalidPostedWithin, s)
	}

	return days, nil
}

// JobCriteria are the conditions of a saved search. A job matches when it meets each condition that is set. Titles,
// keywords, exclusions, locations and seniority are phrases that match whole words, with no difference between upper
// and lower case and with or without accents.
type JobCriteria struct {
	Titles           []string
	Keywords         []string
	Match            KeywordMatch
	Exclusions       []string
	Locations        []string
	Workplaces       []Workplace
	Seniority        []string
	Relocation       bool
	PostedWithinDays int
}

func (c JobCriteria) IsEmpty() bool {
	return len(c.Titles) == 0 && len(c.Keywords) == 0 && len(c.Exclusions) == 0 && len(c.Locations) == 0 &&
		len(c.Workplaces) == 0 && len(c.Seniority) == 0 && !c.Relocation && c.PostedWithinDays == 0
}

// Matches tells if the job meets the conditions:
//   - the title contains one of the titles;
//   - the title or the description contains any keyword, or all of them for MatchAll;
//   - the title and the company contain no exclusion;
//   - the location contains one of the locations;
//   - the workplace is one of the workplaces, or it is unknown;
//   - the title contains one of the seniority phrases;
//   - for Relocation, the title or the description tells about relocation or visa sponsorship.
//
// Matches does not check PostedWithinDays, because that needs the current time. The repository checks it.
func (c JobCriteria) Matches(job Job) bool {
	title := wordText(job.Title)
	content := title + wordText(job.Description)

	switch {
	case len(c.Titles) > 0 && !containsAny(title, c.Titles):
		return false
	case len(c.Keywords) > 0 && c.Match == MatchAll && !containsAll(content, c.Keywords):
		return false
	case len(c.Keywords) > 0 && c.Match != MatchAll && !containsAny(content, c.Keywords):
		return false
	case containsAny(title+wordText(job.Company), c.Exclusions):
		return false
	case len(c.Locations) > 0 && !containsAny(wordText(job.Location), c.Locations):
		return false
	case len(c.Workplaces) > 0 && job.Workplace != WorkplaceUnknown && !slices.Contains(c.Workplaces, job.Workplace):
		return false
	case len(c.Seniority) > 0 && !containsAny(title, c.Seniority):
		return false
	case c.Relocation && !containsAny(content, relocationPhrases):
		return false
	default:
		return true
	}
}

// SavedSearch is a set of conditions with a name. The name is unique, with no difference between upper and lower case.
type SavedSearch struct {
	ID        int64
	Name      string
	Criteria  JobCriteria
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SearchSummary is a saved search and the number of its jobs with the status new, that is, the jobs that the user did
// not look at yet.
type SearchSummary struct {
	Search SavedSearch
	New    int
}

// NewSavedSearch makes a search that is not saved yet. It removes the spaces around the name and the phrases, and it
// removes empty and repeated phrases. An empty Match means MatchAny.
func NewSavedSearch(name string, criteria JobCriteria) (SavedSearch, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return SavedSearch{}, ErrNoSearchName
	}

	match := MatchAny
	if criteria.Match != "" {
		var err error
		if match, err = ParseKeywordMatch(string(criteria.Match)); err != nil {
			return SavedSearch{}, err
		}
	}

	workplaces, err := parseSearchWorkplaces(criteria.Workplaces)
	if err != nil {
		return SavedSearch{}, err
	}

	if criteria.PostedWithinDays < 0 {
		return SavedSearch{}, fmt.Errorf("%w, not %d", ErrInvalidPostedWithin, criteria.PostedWithinDays)
	}

	cleaned := JobCriteria{
		Titles:           cleanPhrases(criteria.Titles),
		Keywords:         cleanPhrases(criteria.Keywords),
		Match:            match,
		Exclusions:       cleanPhrases(criteria.Exclusions),
		Locations:        cleanPhrases(criteria.Locations),
		Workplaces:       workplaces,
		Seniority:        cleanPhrases(criteria.Seniority),
		Relocation:       criteria.Relocation,
		PostedWithinDays: criteria.PostedWithinDays,
	}

	if cleaned.IsEmpty() {
		return SavedSearch{}, ErrNoConditions
	}

	return SavedSearch{Name: name, Criteria: cleaned}, nil
}

func parseSearchWorkplaces(values []Workplace) ([]Workplace, error) {
	parsed := make([]Workplace, 0, len(values))

	for _, value := range values {
		workplace, err := ParseWorkplace(string(value))
		if err != nil || workplace == WorkplaceUnknown {
			return nil, fmt.Errorf("%w %q; use one of: %s", ErrUnknownWorkplace, value, joinStrings(searchWorkplaces))
		}

		parsed = append(parsed, workplace)
	}

	isNotParsed := func(workplace Workplace) bool { return !slices.Contains(parsed, workplace) }

	return slices.DeleteFunc(slices.Clone(searchWorkplaces), isNotParsed), nil
}

// cleanPhrases removes the spaces around each phrase and puts one space between its words. It removes the phrases
// without letters or digits, and the phrases that come again with the same words.
func cleanPhrases(phrases []string) []string {
	cleaned := make([]string, 0, len(phrases))
	seen := make(map[string]bool, len(phrases))

	for _, phrase := range phrases {
		words := wordText(phrase)
		if words == "" || seen[words] {
			continue
		}

		seen[words] = true
		cleaned = append(cleaned, strings.Join(strings.Fields(phrase), " "))
	}

	return cleaned
}

// wordText gives the words of text in lower case without accents, each with one space before and after it, such as
// " senior go developer ". A phrase in this form is in a text in this form only as whole words.
func wordText(text string) string {
	words := strings.FieldsFunc(accentFolds.Replace(strings.ToLower(text)), isWordSeparator)
	if len(words) == 0 {
		return ""
	}

	return " " + strings.Join(words, " ") + " "
}

func isWordSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#'
}

func containsAny(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if words := wordText(phrase); words != "" && strings.Contains(text, words) {
			return true
		}
	}

	return false
}

func containsAll(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if words := wordText(phrase); words != "" && !strings.Contains(text, words) {
			return false
		}
	}

	return true
}
