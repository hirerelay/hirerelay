// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// LanguageLevel tells how well a person knows a language: native, or a level of the Common European Framework of
// Reference (CEFR).
type LanguageLevel string

const (
	LevelNative LanguageLevel = "native"
	LevelC2     LanguageLevel = "c2"
	LevelC1     LanguageLevel = "c1"
	LevelB2     LanguageLevel = "b2"
	LevelB1     LanguageLevel = "b1"
	LevelA2     LanguageLevel = "a2"
	LevelA1     LanguageLevel = "a1"
)

var languageLevels = []LanguageLevel{LevelNative, LevelC2, LevelC1, LevelB2, LevelB1, LevelA2, LevelA1}

var (
	ErrEmptyProfile         = errors.New("give at least one section of the profile")
	ErrNoExperienceRole     = errors.New("give the company and the title of each job")
	ErrNoInstitution        = errors.New("give the institution")
	ErrNoLanguageName       = errors.New("give the name of the language, such as English")
	ErrUnknownLanguageLevel = errors.New("unknown language level")
	ErrNoLinkURL            = errors.New("give the url of the link")
	ErrNoSectionTitle       = errors.New("give the title of the section, such as Certifications")
	ErrInvalidCountry       = errors.New("give a country as its ISO 3166 code of two letters, such as CY or DE")
	ErrInvalidProfileDate   = errors.New("give a date as a year, a year and a month, or a full date, such as 2021, " +
		"2021-03 or 2021-03-15")
)

// profileDateLayouts are the layouts of the dates of a profile, by the length of the date. A CV often gives only the
// year or the month of a date.
var profileDateLayouts = map[int]string{len("2006"): "2006", len("2006-01"): "2006-01", len("2006-01-02"): "2006-01-02"}

func LanguageLevels() []LanguageLevel {
	return slices.Clone(languageLevels)
}

func ParseLanguageLevel(s string) (LanguageLevel, error) {
	level := LanguageLevel(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(languageLevels, level) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownLanguageLevel, s, joinStrings(languageLevels))
	}

	return level, nil
}

// Profile holds the facts about the user that a job search needs: their work, education, skills, languages and right
// to work, and what they look for. It is one JSON document: the database stores it in this form, and the tools give
// and take it in this form. Sections holds the other parts of a CV, such as certifications, so that no fact is lost.
type Profile struct {
	Name              string            `json:"name,omitempty"`
	Headline          string            `json:"headline,omitempty"`
	Summary           string            `json:"summary,omitempty"`
	Contacts          Contacts          `json:"contacts,omitzero"`
	Experience        []Experience      `json:"experience,omitempty"`
	Education         []Education       `json:"education,omitempty"`
	Skills            []string          `json:"skills,omitempty"`
	Languages         []Language        `json:"languages,omitempty"`
	WorkAuthorization WorkAuthorization `json:"work_authorization,omitzero"`
	Preferences       Preferences       `json:"preferences,omitzero"`
	Sections          []Section         `json:"sections,omitempty"`
}

type Contacts struct {
	Email   string `json:"email,omitempty"`
	Phone   string `json:"phone,omitempty"`
	City    string `json:"city,omitempty"`
	Country string `json:"country,omitempty"`
	Links   []Link `json:"links,omitempty"`
}

type Link struct {
	Label string `json:"label,omitempty"`
	URL   string `json:"url"`
}

// Experience is one job. An empty End means that the user works there now.
type Experience struct {
	Company      string   `json:"company"`
	Title        string   `json:"title"`
	Location     string   `json:"location,omitempty"`
	Start        string   `json:"start,omitempty"`
	End          string   `json:"end,omitempty"`
	Description  string   `json:"description,omitempty"`
	Achievements []string `json:"achievements,omitempty"`
	Skills       []string `json:"skills,omitempty"`
}

type Education struct {
	Institution string `json:"institution"`
	Degree      string `json:"degree,omitempty"`
	Field       string `json:"field,omitempty"`
	Start       string `json:"start,omitempty"`
	End         string `json:"end,omitempty"`
}

type Language struct {
	Name  string        `json:"name"`
	Level LanguageLevel `json:"level"`
}

// WorkAuthorization tells where the user can work: the countries of their citizenships and their permits.
type WorkAuthorization struct {
	Citizenships []string `json:"citizenships,omitempty"`
	Permits      []Permit `json:"permits,omitempty"`
}

// Permit is a residence or work permit, such as an EU Blue Card. An empty Until means that the permit has no end.
type Permit struct {
	Country string `json:"country"`
	Kind    string `json:"kind,omitempty"`
	Until   string `json:"until,omitempty"`
}

type Preferences struct {
	RelocationCountries []string `json:"relocation_countries,omitempty"`
	Salary              string   `json:"salary,omitempty"`
	Notes               string   `json:"notes,omitempty"`
}

type Section struct {
	Title string   `json:"title"`
	Items []string `json:"items,omitempty"`
}

// ProfileVersion is one saved form of the profile. Each save adds a version, and the latest version is the profile of
// the user. Version 0 means that the user has no profile yet.
type ProfileVersion struct {
	Version int64
	Profile Profile
	SavedAt time.Time
}

// NewProfile checks a profile and cleans it: it removes the spaces around the texts, the empty and repeated items of
// the lists, and it gives the countries in upper case. The error tells the place of the wrong field, such as
// "experience 2: start".
func NewProfile(profile Profile) (Profile, error) {
	cleaned := Profile{
		Name:     strings.TrimSpace(profile.Name),
		Headline: strings.TrimSpace(profile.Headline),
		Summary:  strings.TrimSpace(profile.Summary),
		Skills:   cleanItems(profile.Skills),
	}

	var err error

	if cleaned.Contacts, err = cleanContacts(profile.Contacts); err != nil {
		return Profile{}, fmt.Errorf("contacts: %w", err)
	}

	if cleaned.Experience, err = cleanEntries(profile.Experience, "experience", cleanExperience); err != nil {
		return Profile{}, err
	}

	if cleaned.Education, err = cleanEntries(profile.Education, "education", cleanEducation); err != nil {
		return Profile{}, err
	}

	if cleaned.Languages, err = cleanEntries(profile.Languages, "language", cleanLanguage); err != nil {
		return Profile{}, err
	}

	if cleaned.WorkAuthorization, err = cleanWorkAuthorization(profile.WorkAuthorization); err != nil {
		return Profile{}, fmt.Errorf("work_authorization: %w", err)
	}

	if cleaned.Preferences, err = cleanPreferences(profile.Preferences); err != nil {
		return Profile{}, fmt.Errorf("preferences: %w", err)
	}

	if cleaned.Sections, err = cleanEntries(profile.Sections, "section", cleanSection); err != nil {
		return Profile{}, err
	}

	if cleaned.IsEmpty() {
		return Profile{}, ErrEmptyProfile
	}

	return cleaned, nil
}

// MissingSections gives the JSON names of the empty sections, so that the model knows what to ask the user. Sections
// is not in the list: a CV does not always have other parts.
func (p Profile) MissingSections() []string {
	sections := []struct {
		name  string
		empty bool
	}{
		{"name", p.Name == ""},
		{"headline", p.Headline == ""},
		{"summary", p.Summary == ""},
		{"contacts", p.Contacts.IsEmpty()},
		{"experience", len(p.Experience) == 0},
		{"education", len(p.Education) == 0},
		{"skills", len(p.Skills) == 0},
		{"languages", len(p.Languages) == 0},
		{"work_authorization", p.WorkAuthorization.IsEmpty()},
		{"preferences", p.Preferences.IsEmpty()},
	}

	missing := make([]string, 0, len(sections))

	for _, section := range sections {
		if section.empty {
			missing = append(missing, section.name)
		}
	}

	return missing
}

func (p Profile) IsEmpty() bool {
	return len(p.MissingSections()) == len(Profile{}.MissingSections()) && len(p.Sections) == 0
}

func (c Contacts) IsEmpty() bool {
	return c.Email == "" && c.Phone == "" && c.City == "" && c.Country == "" && len(c.Links) == 0
}

func (a WorkAuthorization) IsEmpty() bool {
	return len(a.Citizenships) == 0 && len(a.Permits) == 0
}

func (p Preferences) IsEmpty() bool {
	return len(p.RelocationCountries) == 0 && p.Salary == "" && p.Notes == ""
}

// cleanEntries cleans each entry of a list with clean. The error names the entry by its kind and its number from 1.
func cleanEntries[T any](entries []T, kind string, clean func(T) (T, error)) ([]T, error) {
	cleaned := make([]T, 0, len(entries))

	for i, entry := range entries {
		entry, err := clean(entry)
		if err != nil {
			return nil, fmt.Errorf("%s %d: %w", kind, i+1, err)
		}

		cleaned = append(cleaned, entry)
	}

	if len(cleaned) == 0 {
		return nil, nil
	}

	return cleaned, nil
}

func cleanContacts(contacts Contacts) (Contacts, error) {
	cleaned := Contacts{
		Email: strings.TrimSpace(contacts.Email),
		Phone: strings.TrimSpace(contacts.Phone),
		City:  strings.TrimSpace(contacts.City),
	}

	var err error

	if cleaned.Country, err = cleanOptionalCountry(contacts.Country); err != nil {
		return Contacts{}, fmt.Errorf("country: %w", err)
	}

	if cleaned.Links, err = cleanEntries(contacts.Links, "link", cleanLink); err != nil {
		return Contacts{}, err
	}

	return cleaned, nil
}

func cleanLink(link Link) (Link, error) {
	cleaned := Link{Label: strings.TrimSpace(link.Label), URL: strings.TrimSpace(link.URL)}
	if cleaned.URL == "" {
		return Link{}, ErrNoLinkURL
	}

	return cleaned, nil
}

func cleanExperience(job Experience) (Experience, error) {
	cleaned := Experience{
		Company:      strings.TrimSpace(job.Company),
		Title:        strings.TrimSpace(job.Title),
		Location:     strings.TrimSpace(job.Location),
		Description:  strings.TrimSpace(job.Description),
		Achievements: cleanItems(job.Achievements),
		Skills:       cleanItems(job.Skills),
	}

	if cleaned.Company == "" || cleaned.Title == "" {
		return Experience{}, ErrNoExperienceRole
	}

	var err error

	if cleaned.Start, err = cleanProfileDate(job.Start); err != nil {
		return Experience{}, fmt.Errorf("start: %w", err)
	}

	if cleaned.End, err = cleanProfileDate(job.End); err != nil {
		return Experience{}, fmt.Errorf("end: %w", err)
	}

	return cleaned, nil
}

func cleanEducation(education Education) (Education, error) {
	cleaned := Education{
		Institution: strings.TrimSpace(education.Institution),
		Degree:      strings.TrimSpace(education.Degree),
		Field:       strings.TrimSpace(education.Field),
	}

	if cleaned.Institution == "" {
		return Education{}, ErrNoInstitution
	}

	var err error

	if cleaned.Start, err = cleanProfileDate(education.Start); err != nil {
		return Education{}, fmt.Errorf("start: %w", err)
	}

	if cleaned.End, err = cleanProfileDate(education.End); err != nil {
		return Education{}, fmt.Errorf("end: %w", err)
	}

	return cleaned, nil
}

func cleanLanguage(language Language) (Language, error) {
	name := strings.TrimSpace(language.Name)
	if name == "" {
		return Language{}, ErrNoLanguageName
	}

	level, err := ParseLanguageLevel(string(language.Level))
	if err != nil {
		return Language{}, err
	}

	return Language{Name: name, Level: level}, nil
}

func cleanWorkAuthorization(authorization WorkAuthorization) (WorkAuthorization, error) {
	citizenships, err := cleanCountries(authorization.Citizenships)
	if err != nil {
		return WorkAuthorization{}, fmt.Errorf("citizenships: %w", err)
	}

	permits, err := cleanEntries(authorization.Permits, "permit", cleanPermit)
	if err != nil {
		return WorkAuthorization{}, err
	}

	return WorkAuthorization{Citizenships: citizenships, Permits: permits}, nil
}

func cleanPermit(permit Permit) (Permit, error) {
	country, err := cleanCountry(permit.Country)
	if err != nil {
		return Permit{}, err
	}

	until, err := cleanProfileDate(permit.Until)
	if err != nil {
		return Permit{}, fmt.Errorf("until: %w", err)
	}

	return Permit{Country: country, Kind: strings.TrimSpace(permit.Kind), Until: until}, nil
}

func cleanPreferences(preferences Preferences) (Preferences, error) {
	countries, err := cleanCountries(preferences.RelocationCountries)
	if err != nil {
		return Preferences{}, fmt.Errorf("relocation_countries: %w", err)
	}

	cleaned := Preferences{
		RelocationCountries: countries,
		Salary:              strings.TrimSpace(preferences.Salary),
		Notes:               strings.TrimSpace(preferences.Notes),
	}

	return cleaned, nil
}

func cleanSection(section Section) (Section, error) {
	title := strings.TrimSpace(section.Title)
	if title == "" {
		return Section{}, ErrNoSectionTitle
	}

	return Section{Title: title, Items: cleanItems(section.Items)}, nil
}

// cleanItems cleans the items of a list as cleanPhrases does. A list without items gives nil, so that the empty lists
// of a profile are all the same.
func cleanItems(items []string) []string {
	cleaned := cleanPhrases(items)
	if len(cleaned) == 0 {
		return nil
	}

	return cleaned
}

// cleanCountries gives each country once, in upper case. It removes the empty items.
func cleanCountries(countries []string) ([]string, error) {
	cleaned := make([]string, 0, len(countries))

	for _, country := range countries {
		code, err := cleanOptionalCountry(country)
		if err != nil {
			return nil, err
		}

		if code != "" && !slices.Contains(cleaned, code) {
			cleaned = append(cleaned, code)
		}
	}

	if len(cleaned) == 0 {
		return nil, nil
	}

	return cleaned, nil
}

func cleanOptionalCountry(country string) (string, error) {
	if strings.TrimSpace(country) == "" {
		return "", nil
	}

	return cleanCountry(country)
}

// cleanCountry checks only the form of the code: two Latin letters. The list of the ISO codes changes, and a wrong code
// does no harm.
func cleanCountry(country string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(country))

	isLetter := func(r rune) bool { return r >= 'A' && r <= 'Z' }
	if len(code) != 2 || !isLetter(rune(code[0])) || !isLetter(rune(code[1])) {
		return "", fmt.Errorf("%w, not %q", ErrInvalidCountry, country)
	}

	return code, nil
}

func cleanProfileDate(date string) (string, error) {
	date = strings.TrimSpace(date)
	if date == "" {
		return "", nil
	}

	layout, ok := profileDateLayouts[len(date)]
	if !ok {
		return "", fmt.Errorf("%w, not %q", ErrInvalidProfileDate, date)
	}

	if _, err := time.Parse(layout, date); err != nil {
		return "", fmt.Errorf("%w, not %q", ErrInvalidProfileDate, date)
	}

	return date, nil
}
