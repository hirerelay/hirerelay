// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ApplicationChannel is the way that the user sends an application.
type ApplicationChannel string

const (
	ChannelEmail      ApplicationChannel = "email"
	ChannelCareerPage ApplicationChannel = "career_page"
	ChannelLinkedIn   ApplicationChannel = "linkedin"
	ChannelAggregator ApplicationChannel = "aggregator"
	ChannelOther      ApplicationChannel = "other"
)

// ApplicationState tells if the user sent the application. hirerelay does not send it: the user sends it and then
// marks it as sent.
type ApplicationState string

const (
	StateDraft ApplicationState = "draft"
	StateSent  ApplicationState = "sent"
)

var (
	ErrUnknownChannel          = errors.New("unknown application channel")
	ErrUnknownApplicationState = errors.New("unknown application state")
	ErrNoApplicationJob        = errors.New("give the ID of the job")
)

var applicationChannels = []ApplicationChannel{
	ChannelEmail, ChannelCareerPage, ChannelLinkedIn, ChannelAggregator, ChannelOther,
}

var applicationStates = []ApplicationState{StateDraft, StateSent}

func ApplicationChannels() []ApplicationChannel {
	return slices.Clone(applicationChannels)
}

func ParseApplicationChannel(s string) (ApplicationChannel, error) {
	channel := ApplicationChannel(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(applicationChannels, channel) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownChannel, s, joinStrings(applicationChannels))
	}

	return channel, nil
}

func ApplicationStates() []ApplicationState {
	return slices.Clone(applicationStates)
}

func ParseApplicationState(s string) (ApplicationState, error) {
	state := ApplicationState(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(applicationStates, state) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownApplicationState, s, joinStrings(applicationStates))
	}

	return state, nil
}

// Application is the record of one application for a job: the CV and the letter in Markdown, the channel and the
// recipient. ProfileVersion is the version of the profile that the texts come from, or 0. A zero SentAt tells that the
// application is a draft.
type Application struct {
	ID             int64
	JobID          int64
	ProfileVersion int64
	Channel        ApplicationChannel
	Recipient      string
	CV             string
	Letter         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	SentAt         time.Time
}

func (a Application) Sent() bool {
	return !a.SentAt.IsZero()
}

func (a Application) State() ApplicationState {
	if a.Sent() {
		return StateSent
	}

	return StateDraft
}

// ApplicationFilter selects applications for a list. An empty State selects the drafts and the sent applications.
type ApplicationFilter struct {
	State ApplicationState
}

// NewApplication cleans an application that the user or the model gives and checks it. The texts can be empty: the
// user can apply with a CV that hirerelay does not have.
func NewApplication(application Application) (Application, error) {
	if application.JobID <= 0 {
		return Application{}, ErrNoApplicationJob
	}

	channel, err := ParseApplicationChannel(string(application.Channel))
	if err != nil {
		return Application{}, err
	}

	application.Channel = channel
	application.Recipient = strings.Join(strings.Fields(application.Recipient), " ")
	application.CV = strings.TrimSpace(application.CV)
	application.Letter = strings.TrimSpace(application.Letter)

	return application, nil
}

// AfterApplication gives the status of a job after the user sends an application for it. A job at the stage of the
// application or further keeps its status. A rejected or dismissed job comes back into the pipeline, because the user
// tries again.
func (s JobStatus) AfterApplication() JobStatus {
	switch s {
	case StatusNew, StatusShortlisted, StatusRejected, StatusDismissed:
		return StatusApplied
	case StatusApplied, StatusContacted, StatusReplied, StatusInterviewing, StatusOffer:
		return s
	}

	return s
}
