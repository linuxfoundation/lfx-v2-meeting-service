// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventing

import (
	"context"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOccurrenceCalculator_NoRecurrence(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:                   "test-meeting-1",
		Title:                "Test Meeting",
		Description:          "Test Description",
		StartTime:            startTime.Format(time.RFC3339),
		Timezone:             "UTC",
		Duration:             60,
		Recurrence:           nil, // No recurrence
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, false, false, 100)
	require.NoError(t, err)
	require.Len(t, occurrences, 0) // No occurrences for non-recurring meetings
}

func TestOccurrenceCalculator_DailyRecurrence(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndTimes:       5, // 5 occurrences
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	// Include past occurrences for testing
	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	require.Len(t, occurrences, 5)

	// Check first occurrence
	assert.Equal(t, startTime.Unix(), parseOccurrenceID(t, occurrences[0].OccurrenceID))
	assert.Equal(t, startTime.UTC(), occurrences[0].StartTime.UTC())

	// Check second occurrence (next day)
	expectedSecond := startTime.Add(24 * time.Hour)
	assert.Equal(t, expectedSecond.UTC(), occurrences[1].StartTime.UTC())

	// All should have same duration
	for _, occ := range occurrences {
		assert.Equal(t, 60, occ.Duration)
	}
}

// TestOccurrenceCalculator_IANATimezones guards against lfx-self-serve-ops#2386: meetings whose
// RRULE segment carries an IANA tz database name (as opposed to "UTC" or a fixed offset) must
// resolve via time.LoadLocation. In the production container this previously failed with
// "unknown time zone America/Toronto" (and "Europe/Rome") because the runtime image ships no
// /usr/share/zoneinfo and the binary did not embed time/tzdata; the resulting error caused
// CalculateOccurrences to return an empty occurrence list that silently hid the meeting from
// any downstream "upcoming" view, while still succeeding the overall KV->event sync.
func TestOccurrenceCalculator_IANATimezones(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	for _, tz := range []string{"America/Toronto", "Europe/Rome", "Asia/Shanghai"} {
		t.Run(tz, func(t *testing.T) {
			meeting := models.MeetingEventData{
				ID:          "test-meeting-tz",
				Title:       "Test Meeting",
				Description: "Test Description",
				StartTime:   startTime.Format(time.RFC3339),
				Timezone:    tz,
				Duration:    60,
				Recurrence: &models.ZoomMeetingRecurrence{
					Type:           1, // Daily
					RepeatInterval: 1,
					EndTimes:       3,
				},
				CancelledOccurrences: []string{},
				UpdatedOccurrences:   []models.UpdatedOccurrence{},
			}

			occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
			require.NoError(t, err, "a valid IANA timezone name must resolve via time.LoadLocation")
			require.Len(t, occurrences, 3)
		})
	}
}

func TestOccurrenceCalculator_WeeklyRecurrence(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	// Start on Monday, Jan 15, 2024
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           2,     // Weekly
			RepeatInterval: 1,     // Every week
			WeeklyDays:     "2,4", // Monday and Wednesday (2=Mon, 4=Wed)
			EndTimes:       4,     // 4 occurrences
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(occurrences), 2, "Should have at least 2 occurrences")

	// First occurrence should be on Monday
	assert.Equal(t, time.Monday, occurrences[0].StartTime.Weekday())
}

func TestOccurrenceCalculator_MonthlyByDay(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	// Start on Jan 15, 2024
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           3,  // Monthly
			RepeatInterval: 1,  // Every month
			MonthlyDay:     15, // 15th of each month
			EndTimes:       3,  // 3 occurrences
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	require.Len(t, occurrences, 3)

	// Check that each occurrence is on the 15th
	for i, occ := range occurrences {
		assert.Equal(t, 15, occ.StartTime.Day(), "Occurrence %d should be on 15th", i)
	}
}

func TestOccurrenceCalculator_MonthlyByWeekDay(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	// Start on first Tuesday of Jan 2024 (Jan 2)
	startTime := time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           3, // Monthly
			RepeatInterval: 1, // Every month
			MonthlyWeek:    1, // First week
			MonthlyWeekDay: 3, // Tuesday (3=Tuesday)
			EndTimes:       3, // 3 occurrences
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(occurrences), 1, "Should have at least 1 occurrence")

	// All occurrences should be on Tuesday
	for i, occ := range occurrences {
		assert.Equal(t, time.Tuesday, occ.StartTime.Weekday(), "Occurrence %d should be on Tuesday", i)
	}
}

func TestOccurrenceCalculator_WithEndDate(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	endTime := time.Date(2024, 1, 22, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           1,                            // Daily
			RepeatInterval: 1,                            // Every day
			EndDateTime:    endTime.Format(time.RFC3339), // End on Jan 22
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)

	// Should have occurrences from Jan 15 to Jan 22 (8 days)
	assert.LessOrEqual(t, len(occurrences), 8)

	// Last occurrence should not be after end date
	if len(occurrences) > 0 {
		lastOcc := occurrences[len(occurrences)-1]
		assert.True(t, lastOcc.StartTime.Before(endTime) || lastOcc.StartTime.Equal(endTime),
			"Last occurrence should not be after end date")
	}
}

func TestOccurrenceCalculator_CancelledOccurrences(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	// Cancel the second occurrence (using Unix timestamp as occurrence ID)
	secondOccTime := startTime.Add(24 * time.Hour)
	cancelledOccurrenceID := strconv.FormatInt(secondOccTime.Unix(), 10)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndTimes:       5, // 5 occurrences
		},
		CancelledOccurrences: []string{cancelledOccurrenceID},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)

	// Should have 4 occurrences (5 - 1 cancelled)
	assert.Len(t, occurrences, 4)

	// Second occurrence should not be in the list
	for _, occ := range occurrences {
		assert.NotEqual(t, cancelledOccurrenceID, occ.OccurrenceID)
	}
}

func TestOccurrenceCalculator_BiWeeklyRecurrence(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-1",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           2,   // Weekly
			RepeatInterval: 2,   // Every 2 weeks
			WeeklyDays:     "2", // Monday
			EndTimes:       4,   // 4 occurrences
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(occurrences), 2, "Should have at least 2 occurrences")

	if len(occurrences) >= 2 {
		// Check that occurrences are 2 weeks apart
		diff := occurrences[1].StartTime.Sub(occurrences[0].StartTime)
		assert.Equal(t, 14*24*time.Hour, diff, "Occurrences should be 14 days apart")
	}
}

func TestParseByDay(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"1", "SU"},
		{"2", "MO"},
		{"1,3,5", "SU,TU,TH"},
		{"2,3,4,5,6", "MO,TU,WE,TH,FR"},
		{"1,7", "SU,SA"},
	}

	for _, tt := range tests {
		result, err := parseByDay(tt.input)
		require.NoError(t, err)
		assert.Equal(t, tt.expected, result, "Input: %s", tt.input)
	}
}

// TestOccurrenceCalculator_QuarterlyCadenceChange is the regression test for LFXV2-2066.
// When a meeting's cadence is changed to quarterly via an all_following update, the
// occurrence calculator must:
//   - Stop emitting monthly occurrences at the old_occurrence_id boundary (not at new_occurrence_id).
//   - Emit quarterly occurrences starting from the new occurrence.
//   - Not emit any stale replaced occurrences.
//   - Return results sorted by start time.
func TestOccurrenceCalculator_QuarterlyCadenceChange(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())

	// Base meeting: monthly on the 1st Thursday, starting 2025-02-06 (1st Thu of Feb 2025).
	// The Zoom-style pattern is type=3 (Monthly), repeat_interval=1, monthly_week=1, monthly_week_day=5 (Thu).
	// baseStart matches augOldUnix (13:00 UTC) so the base RRULE actually emits the Aug slot —
	// this ensures the bounding assertion would fail under the old (bound-by-new) behaviour.
	baseStart := time.Date(2025, 2, 6, 13, 0, 0, 0, time.UTC)

	// The cadence change to quarterly happens at the August 2025 occurrence.
	// old_occurrence_id: the original August 7 (1st Thu of Aug 2025) monthly slot at 13:00 UTC.
	// new_occurrence_id: August 7 at 14:00 (same date, time adjusted by PCC), unix=1754575200.
	// After the change: repeat_interval=3, so occurrences are every 3 months (Nov, Feb, May …).
	augOldUnix := time.Date(2025, 8, 7, 13, 0, 0, 0, time.UTC).Unix() // original RRULE slot
	augNewUnix := time.Date(2025, 8, 7, 14, 0, 0, 0, time.UTC).Unix() // adjusted anchor
	quarterlyRecurrence := &models.ZoomMeetingRecurrence{
		Type:           3, // Monthly
		RepeatInterval: 3, // Every 3 months = quarterly
		MonthlyWeek:    1, // First week
		MonthlyWeekDay: 5, // Thursday
		EndTimes:       8, // 8 quarterly occurrences
	}

	meeting := models.MeetingEventData{
		ID:          "test-quarterly-meeting",
		Title:       "AAIF Outreach Committee Meeting",
		Description: "Monthly becoming quarterly",
		StartTime:   baseStart.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           3,
			RepeatInterval: 1, // Original: monthly
			MonthlyWeek:    1,
			MonthlyWeekDay: 5,
			EndTimes:       50, // Enough for the test
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences: []models.UpdatedOccurrence{
			{
				OldOccurrenceID: strconv.FormatInt(augOldUnix, 10),
				NewOccurrenceID: strconv.FormatInt(augNewUnix, 10),
				AllFollowing:    true,
				Duration:        60,
				Recurrence:      quarterlyRecurrence,
			},
		},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	require.NotEmpty(t, occurrences, "should have occurrences")

	// Occurrences must be sorted ascending by start time
	for i := 1; i < len(occurrences); i++ {
		prevID, _ := strconv.ParseInt(occurrences[i-1].OccurrenceID, 10, 64)
		currID, _ := strconv.ParseInt(occurrences[i].OccurrenceID, 10, 64)
		assert.Less(t, prevID, currID, "occurrences[%d] must be before occurrences[%d]", i-1, i)
	}

	// No stale replaced occurrence: the original August monthly slot (augOldUnix) must not appear.
	for _, occ := range occurrences {
		occUnix, _ := strconv.ParseInt(occ.OccurrenceID, 10, 64)
		assert.NotEqual(t, augOldUnix, occUnix,
			"stale replaced occurrence (old_occurrence_id) must not appear in the output")
	}

	// Find the anchor occurrence (augNewUnix) — it must be present.
	anchorID := strconv.FormatInt(augNewUnix, 10)
	var foundAnchor bool
	for _, occ := range occurrences {
		if occ.OccurrenceID == anchorID {
			foundAnchor = true
			break
		}
	}
	assert.True(t, foundAnchor, "anchor occurrence (new_occurrence_id) must be present")

	// All occurrences after the cadence change must be >= 3 months apart (quarterly).
	var postChangeOccs []models.Occurrence
	for _, occ := range occurrences {
		occUnix, _ := strconv.ParseInt(occ.OccurrenceID, 10, 64)
		if occUnix >= augNewUnix {
			postChangeOccs = append(postChangeOccs, occ)
		}
	}
	require.GreaterOrEqual(t, len(postChangeOccs), 2, "expected multiple quarterly occurrences after the cadence change")
	for i := 1; i < len(postChangeOccs); i++ {
		gap := postChangeOccs[i].StartTime.Sub(postChangeOccs[i-1].StartTime)
		// 3 months ≈ 88–92 days — assert at least 80 days between occurrences
		assert.GreaterOrEqual(t, gap.Hours(), float64(80*24),
			"quarterly occurrences should be ~3 months apart, got %v between occ %d and %d", gap, i-1, i)
	}
}

// TestOccurrenceCalculator_AllFollowingNoRecurrenceChange verifies that an all_following
// update that changes only title (not recurrence) is handled correctly —
// the inherited recurrence keeps generating occurrences at the original cadence.
// Boundary behaviour: the base segment stops at the anchor occurrence's old_occurrence_id,
// and the all_following segment starts there and generates occurrences with the inherited
// recurrence. If the recurrence has EndTimes=N, the all_following segment generates N
// occurrences from its own start (matching ITX canonical behaviour).
func TestOccurrenceCalculator_AllFollowingNoRecurrenceChange(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())

	// Use EndDateTime so the total number of occurrences is deterministic regardless of which
	// segment inherits it — both base and all_following respect the same terminal date.
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	endDate := time.Date(2024, 1, 19, 23, 59, 59, 0, time.UTC) // 5 daily occurrences total

	// Third occurrence (day 3): all_following update — title changes, no recurrence change.
	thirdOcc := startTime.Add(2 * 24 * time.Hour)
	thirdOccID := strconv.FormatInt(thirdOcc.Unix(), 10)

	meeting := models.MeetingEventData{
		ID:        "test-all-following-no-rec",
		Title:     "Original Title",
		StartTime: startTime.Format(time.RFC3339),
		Timezone:  "UTC",
		Duration:  60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndDateTime:    endDate.Format(time.RFC3339),
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences: []models.UpdatedOccurrence{
			{
				OldOccurrenceID: thirdOccID,
				NewOccurrenceID: thirdOccID,
				AllFollowing:    true,
				Duration:        60,
				Title:           "Updated Title",
				Recurrence:      nil, // No recurrence change — inherit base recurrence
			},
		},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	require.Len(t, occurrences, 5, "should have 5 daily occurrences bounded by EndDateTime")

	// Occurrences must be sorted
	for i := 1; i < len(occurrences); i++ {
		prevID, _ := strconv.ParseInt(occurrences[i-1].OccurrenceID, 10, 64)
		currID, _ := strconv.ParseInt(occurrences[i].OccurrenceID, 10, 64)
		assert.Less(t, prevID, currID, "occurrences must be sorted")
	}

	// Occurrences before the update retain the original title
	assert.Equal(t, "Original Title", occurrences[0].Title)
	assert.Equal(t, "Original Title", occurrences[1].Title)
	// Occurrences from the anchor onward have the updated title
	assert.Equal(t, "Updated Title", occurrences[2].Title)
	assert.Equal(t, "Updated Title", occurrences[3].Title)
	assert.Equal(t, "Updated Title", occurrences[4].Title)
}

// TestGetEffectiveRecurrence verifies that getEffectiveRecurrence returns the correct
// recurrence rule for the LFXV2-2066 scenario: a meeting with a quarterly cadence change.
func TestGetEffectiveRecurrence(t *testing.T) {
	baseRecurrence := &models.ZoomMeetingRecurrence{
		Type:           3,
		RepeatInterval: 1, // monthly
		MonthlyWeek:    1,
		MonthlyWeekDay: 5,
	}
	quarterlyRecurrence := &models.ZoomMeetingRecurrence{
		Type:           3,
		RepeatInterval: 3, // quarterly
		MonthlyWeek:    1,
		MonthlyWeekDay: 5,
	}

	// Cadence change happened in August 2025
	changeUnix := time.Date(2025, 8, 7, 14, 0, 0, 0, time.UTC).Unix()

	meeting := models.MeetingEventData{
		StartTime:  time.Date(2025, 2, 6, 14, 0, 0, 0, time.UTC).Format(time.RFC3339),
		Recurrence: baseRecurrence,
		UpdatedOccurrences: []models.UpdatedOccurrence{
			{
				OldOccurrenceID: strconv.FormatInt(changeUnix-3600, 10),
				NewOccurrenceID: strconv.FormatInt(changeUnix, 10),
				AllFollowing:    true,
				Recurrence:      quarterlyRecurrence,
			},
		},
	}

	// Before the cadence change: should return the base monthly rule
	beforeChange := time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC)
	eff := getEffectiveRecurrence(meeting, beforeChange)
	assert.Equal(t, 1, eff.RepeatInterval, "before the change: should return monthly (interval=1)")

	// After the cadence change: should return the quarterly rule
	afterChange := time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC)
	eff = getEffectiveRecurrence(meeting, afterChange)
	assert.Equal(t, 3, eff.RepeatInterval, "after the change: should return quarterly (interval=3)")

	// Meeting with no all_following updates: always returns the base rule
	noUpdates := models.MeetingEventData{
		Recurrence:         baseRecurrence,
		UpdatedOccurrences: []models.UpdatedOccurrence{},
	}
	eff = getEffectiveRecurrence(noUpdates, afterChange)
	assert.Equal(t, 1, eff.RepeatInterval, "no updates: should always return base rule")

	// A pre-1970 all_following update is skipped when building segments, so it must not
	// supply the indexed rule either.
	preEpoch := models.MeetingEventData{
		Recurrence: baseRecurrence,
		UpdatedOccurrences: []models.UpdatedOccurrence{{
			OldOccurrenceID: "1",
			NewOccurrenceID: "-1000000000000000",
			AllFollowing:    true,
			Recurrence:      quarterlyRecurrence,
		}},
	}
	eff = getEffectiveRecurrence(preEpoch, afterChange)
	assert.Equal(t, 1, eff.RepeatInterval, "pre-1970 update: should return base rule")

	// nil recurrence: should return nil
	nilMeeting := models.MeetingEventData{Recurrence: nil}
	assert.Nil(t, getEffectiveRecurrence(nilMeeting, afterChange))
}

// TestOccurrenceCalculator_OutputIsSorted verifies that the calculator always returns
// occurrences in ascending start-time order regardless of segment iteration order.
func TestOccurrenceCalculator_OutputIsSorted(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Date(2024, 3, 1, 9, 0, 0, 0, time.UTC)

	meeting := models.MeetingEventData{
		ID:        "test-sort",
		StartTime: startTime.Format(time.RFC3339),
		Timezone:  "UTC",
		Duration:  30,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndTimes:       10,
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences:   []models.UpdatedOccurrence{},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)
	require.Len(t, occurrences, 10)

	for i := 1; i < len(occurrences); i++ {
		assert.True(t, occurrences[i].StartTime.After(occurrences[i-1].StartTime),
			"occurrence %d (%v) should be after occurrence %d (%v)",
			i, occurrences[i].StartTime, i-1, occurrences[i-1].StartTime)
	}
}

// Helper function to parse occurrence ID (unix timestamp string) to int64
func parseOccurrenceID(t *testing.T, occurrenceID string) int64 {
	ts, err := strconv.ParseInt(occurrenceID, 10, 64)
	require.NoError(t, err)
	return ts
}

// TestOccurrenceCalculator_BoundedExpansion verifies that crafted KV values cannot cause
// unbounded memory/CPU consumption via the occurrence calculator (CWE-770).
//
// Tests that check RRULE expansion bounds call getRRuleOccurrences directly so they assert
// on the raw slice returned by set.All() — before CalculateOccurrences truncates to
// numOccurrencesToReturn. A test that only checks len(CalculateOccurrences(...)) <= 100 cannot
// detect unbounded materialisation because the truncation masks it.
func TestOccurrenceCalculator_BoundedExpansion(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	startTime := time.Now().Add(24 * time.Hour).Truncate(time.Second) // future meeting

	t.Run("ancient DTSTART with date-terminal stays O(maxOccurrenceCount) via iterator", func(t *testing.T) {
		// When DTSTART is in year 0001 and UNTIL=now+10y (the max clamped horizon), rrule-go's
		// set.All() would materialise ~740k time.Time values; the iterator must stop after
		// maxOccurrenceCount calls instead. Assert on len AND wall-clock time so a regression
		// back to set.All() is detected (set.All() for 740k entries takes >100ms; 1000 iterator
		// calls take <1ms).
		ancient := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
		rec := &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndDateTime:    time.Now().Add(maxOccurrenceHorizon).Format(time.RFC3339), // max horizon
		}
		start := time.Now()
		occurrences, err := calc.getRRuleOccurrences(ancient, "UTC", rec, nil)
		elapsed := time.Since(start)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(occurrences), maxOccurrenceCount,
			"ancient DTSTART with date terminal must not exceed maxOccurrenceCount")
		assert.Less(t, elapsed, 200*time.Millisecond,
			"ancient DTSTART must complete in O(maxOccurrenceCount) time via iterator, not O(series length)")
	})

	t.Run("huge end_times is clamped to maxOccurrenceCount before set.All()", func(t *testing.T) {
		rec := &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndTimes:       2_000_000_000, // crafted: 2 billion
		}
		// Call getRRuleOccurrences directly: this is what set.All() materialises.
		// Without the clamp this would OOM; with it the slice must be <= maxOccurrenceCount.
		occurrences, err := calc.getRRuleOccurrences(startTime, "UTC", rec, nil)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(occurrences), maxOccurrenceCount,
			"huge end_times must be clamped to maxOccurrenceCount before set.All() runs")
	})

	t.Run("far-future end_date_time is clamped to maxOccurrenceHorizon before set.All()", func(t *testing.T) {
		rec := &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndDateTime:    "9999-12-31T00:00:00Z", // crafted: year 9999
		}
		// With FREQ=DAILY and UNTIL=9999 this would be ~2.9M occurrences without the clamp.
		// The horizon clamp limits UNTIL to now+10y → at most ~3650 daily occurrences.
		occurrences, err := calc.getRRuleOccurrences(startTime, "UTC", rec, nil)
		require.NoError(t, err)
		horizonDays := int(maxOccurrenceHorizon.Hours()/24) + 2 // a little slack for DST etc.
		assert.LessOrEqual(t, len(occurrences), horizonDays,
			"far-future end_date_time must be clamped to maxOccurrenceHorizon before set.All() runs")
	})

	t.Run("normal end_times is preserved and not over-clamped", func(t *testing.T) {
		rec := &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndTimes:       3, // legitimate small count
		}
		occurrences, err := calc.getRRuleOccurrences(startTime, "UTC", rec, nil)
		require.NoError(t, err)
		assert.Equal(t, 3, len(occurrences),
			"a legitimate end_times:3 must produce exactly 3 occurrences, not be over-clamped")
	})

	t.Run("negative repeat_interval is rejected", func(t *testing.T) {
		meeting := models.MeetingEventData{
			ID:        "test-meeting-neg-interval",
			StartTime: startTime.Format(time.RFC3339),
			Timezone:  "UTC",
			Duration:  60,
			Recurrence: &models.ZoomMeetingRecurrence{
				Type:           1, // Daily
				RepeatInterval: -1,
				EndTimes:       5,
			},
		}
		_, err := calc.CalculateOccurrences(context.Background(), meeting, false, false, 100)
		require.Error(t, err, "negative repeat_interval must return an error")
	})

	t.Run("huge repeat_interval is rejected", func(t *testing.T) {
		// A near-MaxInt repeat_interval can trigger O(N) month normalization in rrule-go
		// before yielding the second occurrence. Reject anything above 99.
		meeting := models.MeetingEventData{
			ID:        "test-meeting-huge-interval",
			StartTime: startTime.Format(time.RFC3339),
			Timezone:  "UTC",
			Duration:  60,
			Recurrence: &models.ZoomMeetingRecurrence{
				Type:           1, // Daily
				RepeatInterval: 100,
				EndTimes:       5,
			},
		}
		_, err := calc.CalculateOccurrences(context.Background(), meeting, false, false, 100)
		require.Error(t, err, "repeat_interval > 99 must return an error")
	})

	t.Run("out-of-range monthly_week_day is rejected", func(t *testing.T) {
		meeting := models.MeetingEventData{
			ID:        "test-meeting-bad-weekday",
			StartTime: startTime.Format(time.RFC3339),
			Timezone:  "UTC",
			Duration:  60,
			Recurrence: &models.ZoomMeetingRecurrence{
				Type:           3, // Monthly
				RepeatInterval: 1,
				MonthlyWeek:    1,
				MonthlyWeekDay: 99, // invalid: would panic without the bounds check
				EndTimes:       5,
			},
		}
		_, err := calc.CalculateOccurrences(context.Background(), meeting, false, false, 100)
		require.Error(t, err, "out-of-range monthly_week_day must return an error")
	})

	t.Run("segment with KV-supplied far-future old_occurrence_id is bounded before set.All()", func(t *testing.T) {
		// old_occurrence_id in year 9999 becomes boundUnix; formerly this was forwarded as an
		// unclamped UNTIL, bypassing the horizon clamp. Now boundUnix is only used as a
		// post-filter in the loop; the RRULE itself uses the clamped terminal from the recurrence.
		// We verify this by checking that the per-segment expansion (getRRuleOccurrences with nil
		// endTime) produces <= maxOccurrenceCount entries regardless of boundUnix.
		rec := &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			// No end_times, no end_date_time → default COUNT=maxOccurrenceCount
		}
		occurrences, err := calc.getRRuleOccurrences(startTime, "UTC", rec, nil)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(occurrences), maxOccurrenceCount,
			"a segment with no terminal must be bounded by the default COUNT cap, not by an unclamped KV bound")
	})

	t.Run("negative end_times is treated as no-terminal and bounded by default COUNT", func(t *testing.T) {
		// rrule-go normalises COUNT=-1 to Count=0 (no terminal), which would remove the cap.
		// We treat negative end_times as 0 so it falls through to the default COUNT branch.
		rec := &models.ZoomMeetingRecurrence{
			Type:           1, // Daily
			RepeatInterval: 1,
			EndTimes:       -1, // crafted negative value
		}
		occurrences, err := calc.getRRuleOccurrences(startTime, "UTC", rec, nil)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(occurrences), maxOccurrenceCount,
			"negative end_times must be treated as no-terminal and bounded by the default COUNT cap")
	})

	t.Run("all_following with far-future OldOccurrenceID completes without OOM via CalculateOccurrences", func(t *testing.T) {
		// OldOccurrenceID in year 9999 used to become an unclamped UNTIL via the boundUnix passthrough,
		// causing set.All() to materialise ~2.9M time.Time values (FREQ=DAILY from now to year 9999).
		// Now boundUnix is only a post-filter; each segment's RRULE is capped at maxOccurrenceCount.
		// With two segments (base + year-9999 new segment), each capped at 1000, the total is at most
		// 2 * maxOccurrenceCount = 1000 — not millions. The test timeout (60s) enforces the no-hang contract.
		year9999Unix := int64(253402300800) // 9999-12-31T00:00:00Z
		meeting := models.MeetingEventData{
			ID:        "test-meeting-far-future-bound",
			StartTime: startTime.Format(time.RFC3339),
			Timezone:  "UTC",
			Duration:  60,
			Recurrence: &models.ZoomMeetingRecurrence{
				Type:           1, // Daily
				RepeatInterval: 1,
				// No terminal — falls through to default COUNT=maxOccurrenceCount per segment
			},
			UpdatedOccurrences: []models.UpdatedOccurrence{
				{
					OldOccurrenceID: strconv.FormatInt(year9999Unix, 10),
					NewOccurrenceID: strconv.FormatInt(year9999Unix+86400, 10),
					AllFollowing:    true,
				},
			},
		}
		// Must complete without hanging. numOccurrencesToReturn=2001 is higher than 2×maxOccurrenceCount
		// so the truncation there doesn't mask an unbounded per-segment expansion.
		occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, false, false, 2001)
		require.NoError(t, err)
		// Two segments × maxOccurrenceCount each = at most 2 * 1000 = 2000.
		// The old vulnerable path would have returned millions or hung; this must be small.
		assert.LessOrEqual(t, len(occurrences), 2*maxOccurrenceCount,
			"a meeting with a year-9999 OldOccurrenceID must expand at most 2×maxOccurrenceCount entries total")
	})

	t.Run("excessive all_following segments are capped at maxSeriesSegments", func(t *testing.T) {
		// Build 200 all_following updates — each would trigger a full RRULE expansion
		// without the segment cap. The cap keeps the most recent maxSeriesSegments-1 updates
		// (plus the base) so the current active cadence is always included.
		updates := make([]models.UpdatedOccurrence, 200)
		baseUnix := startTime.Unix()
		for i := range updates {
			oldUnix := baseUnix + int64(i)*7*24*3600   // weekly offsets
			newUnix := baseUnix + int64(i+1)*7*24*3600 // shifted by one week
			updates[i] = models.UpdatedOccurrence{
				OldOccurrenceID: strconv.FormatInt(oldUnix, 10),
				NewOccurrenceID: strconv.FormatInt(newUnix, 10),
				AllFollowing:    true,
			}
		}
		meeting := models.MeetingEventData{
			ID:        "test-meeting-many-segments",
			StartTime: startTime.Format(time.RFC3339),
			Timezone:  "UTC",
			Duration:  60,
			Recurrence: &models.ZoomMeetingRecurrence{
				Type:           2, // Weekly
				RepeatInterval: 1,
				EndTimes:       10,
			},
			UpdatedOccurrences: updates,
		}
		// Assert the segment cap directly — CalculateOccurrences always truncates to
		// numOccurrencesToReturn, so asserting on its output cannot detect a missing cap.
		// buildSeriesSegments is the function that enforces maxSeriesSegments.
		segs, err := calc.buildSeriesSegments(meeting)
		require.NoError(t, err)
		assert.Len(t, segs, maxSeriesSegments,
			"200 all_following updates must be capped to maxSeriesSegments by buildSeriesSegments")

		// Also verify CalculateOccurrences completes without hanging (timing enforces the no-hang contract).
		_, err = calc.CalculateOccurrences(context.Background(), meeting, false, false, 100)
		require.NoError(t, err)
	})

	t.Run("never-matching recurrences are rejected before expansion", func(t *testing.T) {
		ancient := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC) // a Monday
		require.Equal(t, time.Monday, ancient.Weekday())
		cases := map[string]*models.ZoomMeetingRecurrence{
			"monthly_day 32":           {Type: 1, RepeatInterval: 1, MonthlyDay: 32},
			"monthly_day -1":           {Type: 3, RepeatInterval: 1, MonthlyDay: -1},
			"monthly_day -40":          {Type: 3, RepeatInterval: 1, MonthlyDay: -40},
			"monthly_week 5":           {Type: 3, RepeatInterval: 1, MonthlyWeek: 5, MonthlyWeekDay: 2},
			"monthly_week 6":           {Type: 3, RepeatInterval: 1, MonthlyWeek: 6, MonthlyWeekDay: 2},
			"monthly_week 53 (panics)": {Type: 3, RepeatInterval: 1, MonthlyWeek: 53, MonthlyWeekDay: 2},
			"monthly_week -2":          {Type: 3, RepeatInterval: 1, MonthlyWeek: -2, MonthlyWeekDay: 2},
			// The 1st Monday is never the 15th: valid fields, but the rule can never match.
			"1st weekday on monthly_day 15": {Type: 3, RepeatInterval: 1, MonthlyWeek: 1, MonthlyWeekDay: 2, MonthlyDay: 15},
			// The last weekday of a 31-day month is the 25th or later; January-only never matches.
			"last weekday on monthly_day 22": {Type: 3, RepeatInterval: 12, MonthlyWeek: -1, MonthlyWeekDay: 2, MonthlyDay: 22},
			// FREQ=DAILY;INTERVAL=7 from a Monday only visits Mondays.
			"daily every 7 days from Monday on Tuesdays":         {Type: 1, RepeatInterval: 7, WeeklyDays: "3"},
			"daily every 14 days from Monday on monthly weekday": {Type: 1, RepeatInterval: 14, MonthlyWeek: 2, MonthlyWeekDay: 3},
		}
		for name, rec := range cases {
			t.Run(name, func(t *testing.T) {
				start := time.Now()
				_, err := calc.getRRuleOccurrences(ancient, "UTC", rec, nil)
				require.Error(t, err)
				assert.Less(t, time.Since(start), 50*time.Millisecond,
					"invalid recurrence must be rejected before rrule-go walks to MAXYEAR")
			})
		}
	})

	t.Run("valid recurrences near the validation boundaries are accepted", func(t *testing.T) {
		tuesday := time.Date(2026, 1, 6, 10, 0, 0, 0, time.UTC)
		require.Equal(t, time.Tuesday, tuesday.Weekday())
		cases := map[string]*models.ZoomMeetingRecurrence{
			"monthly_day 1":                  {Type: 3, RepeatInterval: 1, MonthlyDay: 1, EndTimes: 3},
			"monthly_day 31":                 {Type: 3, RepeatInterval: 1, MonthlyDay: 31, EndTimes: 3},
			"monthly_week -1":                {Type: 3, RepeatInterval: 1, MonthlyWeek: -1, MonthlyWeekDay: 2, EndTimes: 3},
			"monthly_week 4":                 {Type: 3, RepeatInterval: 1, MonthlyWeek: 4, MonthlyWeekDay: 2, EndTimes: 3},
			"2nd weekday on monthly_day 10":  {Type: 3, RepeatInterval: 1, MonthlyWeek: 2, MonthlyWeekDay: 2, MonthlyDay: 10, EndTimes: 3},
			"last weekday on monthly_day 31": {Type: 3, RepeatInterval: 1, MonthlyWeek: -1, MonthlyWeekDay: 2, MonthlyDay: 31, EndTimes: 3},
			// The last Monday is the 22nd only in a 28-day February, which a monthly rule visits.
			"last weekday on monthly_day 22": {Type: 3, RepeatInterval: 1, MonthlyWeek: -1, MonthlyWeekDay: 2, MonthlyDay: 22, EndTimes: 3},
			// The nth prefix is ignored for weekly rules, so monthly_week is not range-checked there.
			"weekly with stale monthly_week 5":    {Type: 2, RepeatInterval: 1, MonthlyWeek: 5, MonthlyWeekDay: 3, EndTimes: 3},
			"daily every 7 days on start weekday": {Type: 1, RepeatInterval: 7, WeeklyDays: "3", EndTimes: 3},
		}
		for name, rec := range cases {
			t.Run(name, func(t *testing.T) {
				occurrences, err := calc.getRRuleOccurrences(tuesday, "UTC", rec, nil)
				require.NoError(t, err)
				assert.Len(t, occurrences, 3)
			})
		}
	})

	t.Run("monthly overlap only counts matches rrule-go would yield", func(t *testing.T) {
		// From 2021-02-23 every 49 months, the last Monday next falls on the 22nd beyond
		// DTSTART + ~292 years (rrule-go's default UNTIL), so rrule-go yields nothing.
		start := time.Date(2021, 2, 23, 10, 0, 0, 0, time.UTC)
		rec := &models.ZoomMeetingRecurrence{Type: 3, RepeatInterval: 49, MonthlyWeek: -1, MonthlyWeekDay: 2, MonthlyDay: 22}
		_, err := calc.getRRuleOccurrences(start, "UTC", rec, nil)
		require.Error(t, err)
	})

	t.Run("daily weekday check uses the segment timezone", func(t *testing.T) {
		// 2026-01-04T23:00Z is a Sunday in UTC but Monday noon in Auckland.
		start := time.Date(2026, 1, 4, 23, 0, 0, 0, time.UTC)
		require.Equal(t, time.Sunday, start.Weekday())

		monday := &models.ZoomMeetingRecurrence{Type: 1, RepeatInterval: 7, WeeklyDays: "2", EndTimes: 3}
		occurrences, err := calc.getRRuleOccurrences(start, "Pacific/Auckland", monday, nil)
		require.NoError(t, err)
		assert.Len(t, occurrences, 3)

		sunday := &models.ZoomMeetingRecurrence{Type: 1, RepeatInterval: 7, WeeklyDays: "1", EndTimes: 3}
		_, err = calc.getRRuleOccurrences(start, "Pacific/Auckland", sunday, nil)
		require.Error(t, err, "the UTC weekday must not be used for a non-UTC segment")
	})

	t.Run("segment starts before 1970 are rejected or skipped", func(t *testing.T) {
		rec := &models.ZoomMeetingRecurrence{Type: 2, RepeatInterval: 1, EndTimes: 3}
		for _, startTime := range []string{"1969-12-31T23:59:59Z", "0000-01-01T10:00:00Z"} {
			meeting := models.MeetingEventData{ID: "test-meeting-ancient", StartTime: startTime, Duration: 60, Recurrence: rec}
			_, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
			require.Error(t, err, "start_time %s must be rejected", startTime)
		}

		// An all_following update whose new start is before 1970 is skipped, not expanded.
		meeting := models.MeetingEventData{
			ID:         "test-meeting-ancient-segment",
			StartTime:  startTime.Format(time.RFC3339),
			Timezone:   "UTC",
			Duration:   60,
			Recurrence: rec,
			UpdatedOccurrences: []models.UpdatedOccurrence{{
				OldOccurrenceID: strconv.FormatInt(startTime.Unix(), 10),
				NewOccurrenceID: "-1000000000000000",
				AllFollowing:    true,
			}},
		}
		segs, err := calc.buildSeriesSegments(meeting)
		require.NoError(t, err)
		assert.Len(t, segs, 1, "a pre-1970 all_following segment must be skipped")
	})

	t.Run("expansion stops once the per-meeting budget is exhausted", func(t *testing.T) {
		updates := make([]models.UpdatedOccurrence, 10)
		for i := range updates {
			unix := startTime.AddDate(0, 0, (i+1)*7).Unix()
			updates[i] = models.UpdatedOccurrence{
				OldOccurrenceID: strconv.FormatInt(unix, 10),
				NewOccurrenceID: strconv.FormatInt(unix, 10),
				AllFollowing:    true,
			}
		}
		meeting := models.MeetingEventData{
			ID:                 "test-meeting-budget",
			StartTime:          startTime.Format(time.RFC3339),
			Timezone:           "UTC",
			Duration:           60,
			Recurrence:         &models.ZoomMeetingRecurrence{Type: 2, RepeatInterval: 1},
			UpdatedOccurrences: updates,
		}
		// Each clock read advances one second: the budget start reads 1s and the check before
		// segment i reads (i+2)s, so a 2.5s budget lets two segments expand and stops the third.
		// This fails if the budget were checked only once rather than between segments.
		budgeted := NewOccurrenceCalculator(slog.Default())
		budgeted.expansionBudget = 2500 * time.Millisecond
		clock := time.Unix(0, 0)
		budgeted.now = func() time.Time {
			clock = clock.Add(time.Second)
			return clock
		}

		_, err := budgeted.CalculateOccurrences(context.Background(), meeting, false, false, 100)
		require.Error(t, err, "exceeding the expansion budget must return an error")
		assert.ErrorIs(t, err, errOccurrenceExpansionTimeout)
		assert.Contains(t, err.Error(), "after 2 of 11 segments")
		assert.True(t, isTransientError(err),
			"a budget timeout depends on load, so it must be retried rather than indexed as no occurrences")

		_, err = calc.CalculateOccurrences(context.Background(), meeting, false, false, 100)
		require.NoError(t, err, "the default budget must not reject a legitimate multi-segment meeting")
	})
}

func TestOccurrenceCalculator_SingleOccurrenceOverrideInfo(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	// Start on Monday, Jan 15, 2024
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	// The 2nd weekly occurrence (Jan 22), moved one day later to Jan 23.
	oldOccurrenceID := strconv.FormatInt(startTime.AddDate(0, 0, 7).Unix(), 10)
	newStart := startTime.AddDate(0, 0, 8)
	newOccurrenceID := strconv.FormatInt(newStart.Unix(), 10)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-override-info",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           2, // Weekly
			RepeatInterval: 1,
			WeeklyDays:     strconv.Itoa(int(startTime.Weekday()) + 1),
			EndTimes:       4,
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences: []models.UpdatedOccurrence{
			{
				AllFollowing:    false,
				Duration:        60,
				OldOccurrenceID: oldOccurrenceID,
				NewOccurrenceID: newOccurrenceID,
			},
		},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)

	var moved, untouched *models.Occurrence
	for i := range occurrences {
		switch occurrences[i].OccurrenceID {
		case newOccurrenceID:
			moved = &occurrences[i]
		case strconv.FormatInt(startTime.Unix(), 10):
			untouched = &occurrences[i]
		}
	}

	require.NotNil(t, moved, "the moved occurrence should be present at its new ID")
	require.NotNil(t, moved.Overridden, "the moved occurrence should carry override info")
	assert.Equal(t, oldOccurrenceID, moved.Overridden.OriginalOccurrenceID)
	assert.Equal(t, time.Unix(startTime.AddDate(0, 0, 7).Unix(), 0).UTC().Format(time.RFC3339), moved.Overridden.OriginalStartTime)

	require.NotNil(t, untouched, "the series' first occurrence should still be present")
	assert.Nil(t, untouched.Overridden, "an untouched occurrence should carry no override info")
}

func TestOccurrenceCalculator_SingleOccurrenceEditWithoutMoveCarriesNoOverrideInfo(t *testing.T) {
	calc := NewOccurrenceCalculator(slog.Default())
	// Start on Monday, Jan 15, 2024
	startTime := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	// The 2nd weekly occurrence (Jan 22), title-only edit -- same ID, never moved.
	sameOccurrenceID := strconv.FormatInt(startTime.AddDate(0, 0, 7).Unix(), 10)

	meeting := models.MeetingEventData{
		ID:          "test-meeting-retitled-not-moved",
		Title:       "Test Meeting",
		Description: "Test Description",
		StartTime:   startTime.Format(time.RFC3339),
		Timezone:    "UTC",
		Duration:    60,
		Recurrence: &models.ZoomMeetingRecurrence{
			Type:           2, // Weekly
			RepeatInterval: 1,
			WeeklyDays:     strconv.Itoa(int(startTime.Weekday()) + 1),
			EndTimes:       4,
		},
		CancelledOccurrences: []string{},
		UpdatedOccurrences: []models.UpdatedOccurrence{
			{
				AllFollowing:    false,
				Duration:        60,
				OldOccurrenceID: sameOccurrenceID,
				NewOccurrenceID: sameOccurrenceID,
				Title:           "Retitled, same time",
			},
		},
	}

	occurrences, err := calc.CalculateOccurrences(context.Background(), meeting, true, false, 100)
	require.NoError(t, err)

	var retitled *models.Occurrence
	for i := range occurrences {
		if occurrences[i].OccurrenceID == sameOccurrenceID {
			retitled = &occurrences[i]
		}
	}

	require.NotNil(t, retitled, "the retitled occurrence should be present")
	assert.Equal(t, "Retitled, same time", retitled.Title)
	assert.Nil(t, retitled.Overridden, "an edit that never changed the occurrence's time should carry no override info")
}
