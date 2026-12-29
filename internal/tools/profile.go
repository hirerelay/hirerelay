// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

type profileOutput struct {
	Version int64          `json:"version" jsonschema:"the number of the saved version; 0: the user has no profile yet"`
	SavedAt string         `json:"saved_at,omitempty"`
	Profile domain.Profile `json:"profile"`
	Missing []string       `json:"missing" jsonschema:"the empty sections of the profile"`
}

type saveProfileOutput struct {
	profileOutput
	Changed bool `json:"changed" jsonschema:"false: the profile is the same as the saved one, so no version was added"`
}

func getProfileTool(profileService ProfileService) Tool {
	getProfile := func(ctx context.Context, _ noInput) (profileOutput, error) {
		current, err := profileService.Current(ctx)
		if err != nil {
			return profileOutput{}, err
		}

		return profileOutputOf(current), nil
	}

	return mustNewTool(Tool{
		Name:  "get_profile",
		Title: "Read the profile of the user",
		Description: "Read the profile of the user: the facts about their work, education, skills, languages and " +
			"right to work, and what they look for. Use it to judge how a job fits the user and to write a CV or a " +
			"cover letter for a job. missing names the empty sections: ask the user about them when they matter. " +
			"Version 0 means that the user has no profile yet: ask the user for their CV.",
		SideEffect: SideEffectRead,
	}, getProfile)
}

func saveProfileTool(profileService ProfileService) Tool {
	saveProfile := func(ctx context.Context, input domain.Profile) (saveProfileOutput, error) {
		saved, changed, err := profileService.Save(ctx, input)
		if err != nil {
			return saveProfileOutput{}, err
		}

		return saveProfileOutput{profileOutput: profileOutputOf(saved), Changed: changed}, nil
	}

	tool := mustNewTool(Tool{
		Name:  "save_profile",
		Title: "Save the profile of the user",
		Description: "Save the whole profile of the user as a new version; the earlier versions stay. Read the " +
			"profile with get_profile first and keep each fact that the user did not ask to change: a field that " +
			"you leave out becomes empty. Put in only the facts that the CV of the user or the user gives, and do " +
			"not add or improve facts. Before you save, show the user a short summary of the profile or of the " +
			"changes, and save only when the user agrees. A CV or a cover letter for one job does not go in the " +
			"profile. Dates are a year, a year and a month, or a full date, such as 2021-03; leave out end for " +
			"the current job. Countries are ISO 3166 codes of two letters, such as CY or DE. Put the parts of a " +
			"CV that have no field, such as certifications or volunteer work, in sections.",
		SideEffect: SideEffectLocal,
	}, saveProfile)
	tool.InputSchema.Properties["languages"].Items.Properties["level"].Enum = languageLevelEnum()

	return tool
}

func profileOutputOf(version domain.ProfileVersion) profileOutput {
	return profileOutput{
		Version: version.Version,
		SavedAt: formatOptionalTime(version.SavedAt),
		Profile: version.Profile,
		Missing: version.Profile.MissingSections(),
	}
}

func languageLevelEnum() []any {
	levels := domain.LanguageLevels()

	enum := make([]any, len(levels))
	for i, level := range levels {
		enum[i] = string(level)
	}

	return enum
}
