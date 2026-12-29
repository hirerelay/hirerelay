// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"
	"slices"

	"github.com/hirerelay/hirerelay/internal/domain"
)

// JobApplication is an application with its job.
type JobApplication struct {
	Application domain.Application
	Job         domain.Job
}

// ExportedApplication is an application with its job and the path of the exported CV.
type ExportedApplication struct {
	JobApplication

	CVPath string
}

type ApplicationUseCase struct {
	applicationService applicationService
	jobService         jobService
	profileService     profileService
	exportService      exportService
}

func NewApplicationUseCase(
	applicationService applicationService,
	jobService jobService,
	profileService profileService,
	exportService exportService,
) *ApplicationUseCase {
	return &ApplicationUseCase{
		applicationService: applicationService,
		jobService:         jobService,
		profileService:     profileService,
		exportService:      exportService,
	}
}

// Save adds or replaces a draft for a job that exists. The draft records the current version of the profile, because
// the model writes the texts from it.
func (u *ApplicationUseCase) Save(ctx context.Context, application domain.Application) (domain.Application, error) {
	if application.JobID > 0 {
		if _, err := u.jobService.Details(ctx, application.JobID); err != nil {
			return domain.Application{}, err
		}
	}

	current, err := u.profileService.Current(ctx)
	if err != nil {
		return domain.Application{}, err
	}

	application.ProfileVersion = current.Version

	return u.applicationService.Save(ctx, application)
}

// MarkSent records that the user sent the application and moves its job to applied, unless the job is at that stage
// or further. An application that was sent before keeps its time of sending, so a call that failed can be repeated.
func (u *ApplicationUseCase) MarkSent(ctx context.Context, id int64) (JobApplication, error) {
	application, err := u.applicationService.MarkSent(ctx, id)
	if err != nil {
		return JobApplication{}, err
	}

	details, err := u.jobService.Details(ctx, application.JobID)
	if err != nil {
		return JobApplication{}, err
	}

	if status := details.Job.Status.AfterApplication(); status != details.Job.Status {
		details, err = u.jobService.Update(ctx, application.JobID, domain.JobUpdate{Status: status})
		if err != nil {
			return JobApplication{}, err
		}
	}

	return JobApplication{Application: application, Job: details.Job}, nil
}

// Export writes the CV of an application as a PDF file, named after the user in the current profile, and gives the
// path. It works for drafts and for sent applications.
func (u *ApplicationUseCase) Export(ctx context.Context, id int64) (ExportedApplication, error) {
	application, err := u.applicationService.ByID(ctx, id)
	if err != nil {
		return ExportedApplication{}, err
	}

	details, err := u.jobService.Details(ctx, application.JobID)
	if err != nil {
		return ExportedApplication{}, err
	}

	current, err := u.profileService.Current(ctx)
	if err != nil {
		return ExportedApplication{}, err
	}

	path, err := u.exportService.WriteCV(ctx, application, details.Job, current.Profile.Name)
	if err != nil {
		return ExportedApplication{}, err
	}

	exported := ExportedApplication{
		JobApplication: JobApplication{Application: application, Job: details.Job},
		CVPath:         path,
	}

	return exported, nil
}

// Matching returns the applications that match the filter, each with its job, the last sent or changed first.
func (u *ApplicationUseCase) Matching(
	ctx context.Context, filter domain.ApplicationFilter,
) ([]JobApplication, error) {
	applications, err := u.applicationService.Matching(ctx, filter)
	if err != nil {
		return nil, err
	}

	jobIDs := make([]int64, len(applications))
	for i, application := range applications {
		jobIDs[i] = application.JobID
	}

	slices.Sort(jobIDs)

	jobs, err := u.jobService.ByIDs(ctx, slices.Compact(jobIDs))
	if err != nil {
		return nil, err
	}

	jobApplications := make([]JobApplication, len(applications))
	for i, application := range applications {
		jobApplications[i] = JobApplication{Application: application, Job: jobs[application.JobID]}
	}

	return jobApplications, nil
}
