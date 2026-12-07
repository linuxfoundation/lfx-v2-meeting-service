// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package eventing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain/models"
	"github.com/teambition/rrule-go"
)

const (
	meetingEndBuffer = 40 * time.Minute

	// maxOccurrenceCount is the hard cap applied in two places:
	// (1) the RRULE COUNT terminal: KV-supplied end_times values above this are clamped,
	//     preventing a crafted large value from materialising billions of time.Time values.
	// (2) the lazy iterator in getRRuleOccurrences: the iterator stops after this many calls,
	//     bounding CPU and allocation to O(maxOccurrenceCount) per segment regardless of
	//     DTSTART age or the RRULE terminal.
	maxOccurrenceCount = 1000
	// maxOccurrenceHorizon caps the RRULE UNTIL terminal to a fixed window forward from now,
	// preventing a far-future KV-supplied end_date_time from generating millions of occurrences.
	maxOccurrenceHorizon = 10 * 365 * 24 * time.Hour
	// maxSeriesSegments caps the number of series segments derived from updated_occurrences
	// to prevent a crafted long all_following array from multiplying RRULE expansions.
	maxSeriesSegments = 100
	// maxExpansionDuration is the cumulative wall-clock budget for expanding all series segments
	// of one meeting. The COUNT/UNTIL/iterator caps only bound yielded occurrences: a rule that
	// never matches makes rrule-go walk from DTSTART to its MAXYEAR (9999) inside a single
	// iterator call, and rrule-go only checks UNTIL against a matching candidate. The budget is
	// checked between segments, so total work is bounded by the budget plus one segment.
	maxExpansionDuration = 2 * time.Second
	// minSegmentStartUnix is the earliest accepted segment start (1970-01-01T00:00:00Z).
	// start_time and all_following new_occurrence_id are KV-supplied with no lower bound; an
	// ancient DTSTART lengthens a non-yielding rrule-go walk without limit (it runs to MAXYEAR
	// in one uninterruptible call) and a year-0 DTSTART panics inside rrule-go.
	minSegmentStartUnix = 0
)

var weekdaysABBRV = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}
var typeName = []string{"Daily", "Weekly", "Monthly"}

// errOccurrenceExpansionTimeout marks an expansion stopped by the expansion budget. Unlike a
// validation error it depends on load rather than on the data, so callers must not treat the
// empty result as the meeting's occurrences; isTransientError classifies it as retryable.
var errOccurrenceExpansionTimeout = errors.New("occurrence expansion timeout")

// OccurrenceCalculator calculates meeting occurrences based on RRULE recurrence patterns.
// The algorithm mirrors the canonical ITX CalculateOccurrencesV2 logic to ensure that
// what is stored in OpenSearch matches what ITX computes.
type OccurrenceCalculator struct {
	logger *slog.Logger
	// expansionBudget is the cumulative segment-expansion budget per CalculateOccurrences call.
	expansionBudget time.Duration
	// now is the clock the expansion budget is measured with.
	now func() time.Time
}

// NewOccurrenceCalculator creates a new occurrence calculator
func NewOccurrenceCalculator(logger *slog.Logger) *OccurrenceCalculator {
	return &OccurrenceCalculator{
		logger:          logger,
		expansionBudget: maxExpansionDuration,
		now:             time.Now,
	}
}

// seriesSegment represents a contiguous run of occurrences governed by a single recurrence pattern.
// The base segment starts at the meeting's original StartTime.
// Each all_following updated occurrence starts a new segment.
type seriesSegment struct {
	startUnix         int64 // unix timestamp of this segment's first occurrence
	oldOccurrenceUnix int64 // for all_following segments: the original occurrence being replaced (0 for base)
	timezone          string
	recurrence        *models.ZoomMeetingRecurrence
	duration          int
	title             string
	description       string
}

// CalculateOccurrences generates occurrence objects for a recurring meeting.
//
// The implementation is a port of ITX's CalculateOccurrencesV2:
//  1. Build contiguous series segments (base + each all_following update).
//  2. Expand each segment via RRULE, bounded by the next segment's oldOccurrenceUnix
//     (the original-timeline occurrence that the next cadence change replaces).
//  3. Global dedup: skip any occurrence that is replaced by an all_following update,
//     except for the anchor occurrence of the segment that owns it.
//  4. Overlay single (non-all_following) updated occurrences.
//  5. Sort by occurrence ID (unix timestamp) and apply the limit.
//
// This is the canonical algorithm — diverging from it causes occurrence/rule mismatch
// between OpenSearch (written here) and ITX (the source of truth).
func (c *OccurrenceCalculator) CalculateOccurrences(
	ctx context.Context,
	meeting models.MeetingEventData,
	pastOccurrences bool,
	includeCancelled bool,
	numOccurrencesToReturn int,
) ([]models.Occurrence, error) {
	if meeting.Recurrence == nil {
		return nil, nil
	}

	// 1. Build series segments
	segments, err := c.buildSeriesSegments(meeting)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(segments, func(a, b seriesSegment) int {
		return cmp.Compare(a.startUnix, b.startUnix)
	})

	// Build a global map: originalOccurrenceID → segment index, for replaced-occurrence dedup.
	// An occurrence that appears here is "owned" by the replacing segment (not the base series).
	oldOccurrenceToSegmentIndex := make(map[string]int)
	for i, seg := range segments {
		if seg.oldOccurrenceUnix > 0 {
			oldID := strconv.FormatInt(seg.oldOccurrenceUnix, 10)
			oldOccurrenceToSegmentIndex[oldID] = i
		}
	}

	// 2. Expand segments
	occurrencesByID := make(map[string]models.Occurrence)
	expansionStart := c.now()
	for si, seg := range segments {
		// A single expansion cannot be interrupted, so enforce the budget between segments:
		// a crafted never-matching rule repeated across many all_following segments would
		// otherwise multiply the per-segment walk to MAXYEAR.
		if c.now().Sub(expansionStart) > c.expansionBudget {
			return nil, fmt.Errorf("%w: exceeded %s budget after %d of %d segments",
				errOccurrenceExpansionTimeout, c.expansionBudget, si, len(segments))
		}

		var boundUnix int64

		if seg.oldOccurrenceUnix == 0 {
			// Base segment: check if an earlier all_following segment bounds it
			for i := 0; i < si; i++ {
				prevSeg := segments[i]
				if prevSeg.oldOccurrenceUnix > 0 && prevSeg.startUnix < seg.startUnix {
					boundUnix = prevSeg.oldOccurrenceUnix
					c.logger.DebugContext(ctx, "base segment bounded by earlier all_following segment",
						"base_start", seg.startUnix, "bound_at", boundUnix)
					break
				}
			}
		}

		// If not yet bounded, check the next segment
		if boundUnix == 0 && si+1 < len(segments) {
			nextSeg := segments[si+1]
			switch {
			case nextSeg.oldOccurrenceUnix == 0 && seg.oldOccurrenceUnix > 0 && seg.startUnix < nextSeg.startUnix:
				// all_following segment starts before the base segment — don't bound it
				c.logger.DebugContext(ctx, "all_following segment starts before base; not bounding",
					"seg_start", seg.startUnix, "base_start", nextSeg.startUnix)
			case nextSeg.oldOccurrenceUnix > 0:
				boundUnix = nextSeg.oldOccurrenceUnix
			default:
				boundUnix = nextSeg.startUnix
			}
		}

		segTimezone := seg.timezone
		if segTimezone == "" {
			segTimezone = "UTC"
		}
		segStart := time.Unix(seg.startUnix, 0)
		// Pass nil so getRRule uses the clamped COUNT/UNTIL logic from the recurrence fields.
		// The boundUnix filter is applied per-occurrence in the loop below (line "Stop when we reach
		// the boundary"). Forwarding boundUnix as UNTIL would bypass the COUNT/horizon clamps because
		// getRRule skips them when endTime != nil, and boundUnix itself is a KV-supplied unix timestamp
		// (old_occurrence_id) with no range check — a year-9999 value would become an unclamped UNTIL.
		rruleOccurrences, err := c.getRRuleOccurrences(segStart, segTimezone, seg.recurrence, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to get rrule occurrences for segment starting at %d: %w", seg.startUnix, err)
		}
		c.logger.DebugContext(ctx, "segment expanded",
			"meeting_id", meeting.ID, "segment_idx", si,
			"seg_start", seg.startUnix, "bound", boundUnix,
			"occurrences_count", len(rruleOccurrences))

		for _, o := range rruleOccurrences {
			// Stop when we reach the boundary of the next segment
			if boundUnix > 0 && o.Unix() >= boundUnix {
				break
			}
			if !pastOccurrences && isOccurrencePast(o, seg.duration) {
				continue
			}
			occurrenceID := strconv.FormatInt(o.Unix(), 10)

			// Global dedup: skip occurrences replaced by an all_following update,
			// unless this is the anchor of the current segment (the occurrence that triggers the new pattern).
			if segIdx, isReplaced := oldOccurrenceToSegmentIndex[occurrenceID]; isReplaced {
				isCurrentAnchor := seg.oldOccurrenceUnix > 0 &&
					occurrenceID == strconv.FormatInt(seg.oldOccurrenceUnix, 10) &&
					segIdx == si
				if !isCurrentAnchor {
					continue
				}
			}

			// Recurrence is only stamped on the anchor of an all_following segment.
			// Base-segment occurrences never carry a Recurrence field.
			var rec *models.ZoomMeetingRecurrence
			if seg.oldOccurrenceUnix > 0 && o.Unix() == seg.startUnix {
				rec = seg.recurrence
			}

			title := seg.title
			if title == "" {
				title = meeting.Title
			}
			description := seg.description
			if description == "" {
				description = meeting.Description
			}

			occ := models.Occurrence{
				OccurrenceID: occurrenceID,
				StartTime:    o.UTC(),
				Duration:     seg.duration,
				IsCancelled:  false,
				Title:        title,
				Description:  description,
				Recurrence:   rec,
			}

			if slices.Contains(meeting.CancelledOccurrences, occurrenceID) {
				if !includeCancelled {
					continue
				}
				occ.IsCancelled = true
			}

			occurrencesByID[occurrenceID] = occ
		}
	}

	// 3. Overlay single (non-all_following) updated occurrences.
	//    These override individual occurrences without starting a new recurrence series.
	var singles []models.UpdatedOccurrence
	allFollowingByOldID := make(map[string]models.UpdatedOccurrence)
	for _, uo := range meeting.UpdatedOccurrences {
		if uo.AllFollowing {
			allFollowingByOldID[uo.OldOccurrenceID] = uo
		} else {
			singles = append(singles, uo)
		}
	}
	slices.SortFunc(singles, func(a, b models.UpdatedOccurrence) int {
		ai, _ := strconv.ParseInt(a.NewOccurrenceID, 10, 64)
		bi, _ := strconv.ParseInt(b.NewOccurrenceID, 10, 64)
		return cmp.Compare(ai, bi)
	})

	for _, uo := range singles {
		delete(occurrencesByID, uo.OldOccurrenceID)

		// If an all_following update generated an occurrence at a different ID for the same
		// original occurrence, remove it too (the single update takes priority).
		if afUo, found := allFollowingByOldID[uo.OldOccurrenceID]; found {
			if afUo.NewOccurrenceID != uo.NewOccurrenceID {
				delete(occurrencesByID, afUo.NewOccurrenceID)
			}
		}

		newUnix, err := strconv.ParseInt(uo.NewOccurrenceID, 10, 64)
		if err != nil {
			c.logger.DebugContext(ctx, "skipping single updated occurrence with unparseable NewOccurrenceID",
				"new_occurrence_id", uo.NewOccurrenceID)
			continue
		}
		newStart := time.Unix(newUnix, 0)

		// Inherit defaults from the effective segment at this time, then apply the override.
		// If this old_occurrence_id was also claimed by an all_following update, prefer that
		// segment's properties — the single update's new time may precede the all_following
		// anchor, which would otherwise cause effectiveSegmentForTime to fall back to base.
		eff := effectiveSegmentForTime(segments, newUnix)
		if afUo, found := allFollowingByOldID[uo.OldOccurrenceID]; found {
			if anchorUnix, err := strconv.ParseInt(afUo.NewOccurrenceID, 10, 64); err == nil {
				eff = effectiveSegmentForTime(segments, anchorUnix)
			}
		}
		duration := eff.duration
		if duration == 0 {
			duration = meeting.Duration
		}
		if uo.Duration != 0 {
			duration = uo.Duration
		}

		if !pastOccurrences && isOccurrencePast(newStart, duration) {
			continue
		}

		title := uo.Title
		if title == "" {
			title = eff.title
		}
		if title == "" {
			title = meeting.Title
		}
		description := uo.Description
		if description == "" {
			description = eff.description
		}
		if description == "" {
			description = meeting.Description
		}

		occ := models.Occurrence{
			OccurrenceID: uo.NewOccurrenceID,
			StartTime:    newStart.UTC(),
			Duration:     duration,
			IsCancelled:  false,
			Title:        title,
			Description:  description,
			Recurrence:   nil, // Single updates never start a new recurrence series
			Overridden:   occurrenceOverrideInfo(ctx, uo, c.logger),
		}
		if slices.Contains(meeting.CancelledOccurrences, uo.NewOccurrenceID) {
			if !includeCancelled {
				continue
			}
			occ.IsCancelled = true
		}
		occurrencesByID[occ.OccurrenceID] = occ
	}

	// 4. Sort and apply the occurrence limit
	result := make([]models.Occurrence, 0, len(occurrencesByID))
	for _, occ := range occurrencesByID {
		result = append(result, occ)
	}
	slices.SortFunc(result, func(a, b models.Occurrence) int {
		ai, _ := strconv.ParseInt(a.OccurrenceID, 10, 64)
		bi, _ := strconv.ParseInt(b.OccurrenceID, 10, 64)
		return cmp.Compare(ai, bi)
	})
	if numOccurrencesToReturn > 0 && len(result) > numOccurrencesToReturn {
		result = result[:numOccurrencesToReturn]
	}

	c.logger.DebugContext(ctx, "calculated occurrences",
		"meeting_id", meeting.ID, "count", len(result))
	return result, nil
}

// buildSeriesSegments builds the ordered list of contiguous series segments for a meeting.
// The base segment covers the meeting's original recurrence pattern.
// Each all_following updated occurrence starts a new segment from its NewOccurrenceID,
// inheriting duration/title/description/recurrence from the previous segment when not set.
func (c *OccurrenceCalculator) buildSeriesSegments(meeting models.MeetingEventData) ([]seriesSegment, error) {
	startObj, err := time.Parse(time.RFC3339, meeting.StartTime)
	if err != nil {
		return nil, fmt.Errorf("failed to parse meeting start_time %q: %w", meeting.StartTime, err)
	}
	if startObj.Unix() < minSegmentStartUnix {
		return nil, fmt.Errorf("meeting start_time %q is before 1970-01-01", meeting.StartTime)
	}

	base := seriesSegment{
		startUnix:   startObj.Unix(),
		timezone:    meeting.Timezone,
		recurrence:  meeting.Recurrence,
		duration:    meeting.Duration,
		title:       meeting.Title,
		description: meeting.Description,
	}
	segments := []seriesSegment{base}

	// Collect and sort all_following updates by their new start time (ascending)
	var updates []models.UpdatedOccurrence
	for _, uo := range meeting.UpdatedOccurrences {
		if uo.AllFollowing {
			updates = append(updates, uo)
		}
	}
	slices.SortFunc(updates, func(a, b models.UpdatedOccurrence) int {
		ai, _ := strconv.ParseInt(a.NewOccurrenceID, 10, 64)
		bi, _ := strconv.ParseInt(b.NewOccurrenceID, 10, 64)
		return cmp.Compare(ai, bi)
	})

	// Build segments by inheriting forward — each update only overrides what it explicitly sets.
	// Cap segments to bound total RRULE expansion cost: each segment calls getRRuleOccurrences independently.
	// When updates exceed the cap, keep the most recent (maxSeriesSegments-1) updates and drop the oldest.
	// Dropping the oldest is correct: for upcoming occurrences only the current active cadence matters,
	// and the most recent updates define it. Dropping the newest (breaking early on an ascending-sorted
	// slice) would silently omit the current cadence — the opposite of what we want.
	// Log a warning with counts so operators can detect the condition in their log pipeline.
	if len(updates) > maxSeriesSegments-1 {
		omitted := len(updates) - (maxSeriesSegments - 1)
		c.logger.Warn("all_following segment count exceeds limit; oldest updates omitted",
			"limit", maxSeriesSegments,
			"total_updates", len(updates),
			"omitted", omitted)
		updates = updates[omitted:]
	}
	curr := base
	for _, uo := range updates {
		newUnix, err := strconv.ParseInt(uo.NewOccurrenceID, 10, 64)
		if err != nil {
			c.logger.Warn("failed to parse NewOccurrenceID for all_following update, skipping",
				"new_occurrence_id", uo.NewOccurrenceID)
			continue
		}
		if newUnix < minSegmentStartUnix {
			c.logger.Warn("NewOccurrenceID for all_following update is before 1970-01-01, skipping",
				"new_occurrence_id", uo.NewOccurrenceID)
			continue
		}
		oldUnix, err := strconv.ParseInt(uo.OldOccurrenceID, 10, 64)
		if err != nil {
			c.logger.Warn("failed to parse OldOccurrenceID for all_following update, skipping",
				"old_occurrence_id", uo.OldOccurrenceID)
			continue
		}
		if uo.Timezone != "" {
			curr.timezone = uo.Timezone
		}
		if uo.Recurrence != nil {
			curr.recurrence = uo.Recurrence
		}
		if uo.Duration != 0 {
			curr.duration = uo.Duration
		}
		if uo.Title != "" {
			curr.title = uo.Title
		}
		if uo.Description != "" {
			curr.description = uo.Description
		}
		segments = append(segments, seriesSegment{
			startUnix:         newUnix,
			oldOccurrenceUnix: oldUnix,
			timezone:          curr.timezone,
			recurrence:        curr.recurrence,
			duration:          curr.duration,
			title:             curr.title,
			description:       curr.description,
		})
	}
	return segments, nil
}

// effectiveSegmentForTime returns the segment that governs a given unix timestamp.
// Segments must be sorted by startUnix ascending before calling this.
func effectiveSegmentForTime(segments []seriesSegment, unix int64) seriesSegment {
	if len(segments) == 0 {
		return seriesSegment{}
	}
	eff := segments[0]
	for _, seg := range segments {
		if seg.startUnix <= unix {
			eff = seg
		} else {
			break
		}
	}
	return eff
}

// getEffectiveRecurrence returns the recurrence rule that is active as of time t.
// It walks the all_following updates sorted by start time and returns the last one
// whose segment start is strictly before t — mirroring ITX's GetRecurrenceAtTime logic.
// If no all_following update has started strictly before t, the base recurrence is returned.
func getEffectiveRecurrence(meeting models.MeetingEventData, t time.Time) *models.ZoomMeetingRecurrence {
	if meeting.Recurrence == nil {
		return nil
	}

	type entry struct {
		startUnix int64
		rec       *models.ZoomMeetingRecurrence
	}
	var entries []entry
	for _, uo := range meeting.UpdatedOccurrences {
		if !uo.AllFollowing || uo.Recurrence == nil {
			continue
		}
		unix, err := strconv.ParseInt(uo.NewOccurrenceID, 10, 64)
		// Skip updates buildSeriesSegments skips, so the indexed rule matches the occurrences.
		if err != nil || unix < minSegmentStartUnix {
			continue
		}
		entries = append(entries, entry{startUnix: unix, rec: uo.Recurrence})
	}
	slices.SortFunc(entries, func(a, b entry) int {
		return cmp.Compare(a.startUnix, b.startUnix)
	})

	current := meeting.Recurrence
	for _, e := range entries {
		// Use the same "strictly after" test as ITX's GetRecurrenceAtTime.
		if t.After(time.Unix(e.startUnix, 0)) {
			current = e.rec
		}
	}
	return current
}

func isOccurrencePast(startTime time.Time, duration int) bool {
	return startTime.Add(time.Duration(duration) * time.Minute).Add(meetingEndBuffer).Before(time.Now())
}

// timeInLocation returns error if name is invalid or empty.
// Otherwise, it returns the time for the given location. Example:
// if name == "Asia/Shanghai", returned time is in "Asia/Shanghai".
func timeInLocation(t time.Time, name string) (time.Time, error) {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.Time{}, err
	}

	return t.In(loc), err
}

// getRRuleOccurrences given a start time, optional timezone, and recurrence pattern, calculates and returns
// the list of occurrence times.
func (c *OccurrenceCalculator) getRRuleOccurrences(startTime time.Time, timezone string, recurrence *models.ZoomMeetingRecurrence, endTime *time.Time) ([]time.Time, error) {
	rruleString, err := c.getRRule(recurrence, endTime)
	if err != nil {
		return nil, err
	}

	if timezone != "" {
		startTime, err = timeInLocation(startTime, timezone)
		if err != nil {
			return nil, err
		}
	}

	// FREQ=DAILY with an INTERVAL that is a multiple of 7 only ever visits DTSTART's weekday
	// (in the segment timezone), so a BYDAY that excludes it never matches and rrule-go would
	// walk to MAXYEAR. Every field is individually valid, so this needs the resolved start.
	if days := dailyByDayWeekdays(recurrence); len(days) > 0 &&
		recurrence.RepeatInterval > 0 && recurrence.RepeatInterval%7 == 0 &&
		!slices.Contains(days, int(startTime.Weekday())+1) {
		return nil, fmt.Errorf("invalid daily recurrence: repeat_interval %d from a %s never reaches weekly_days %q",
			recurrence.RepeatInterval, startTime.Weekday(), recurrence.WeeklyDays)
	}
	// Likewise, a monthly nth weekday combined with a day of month only matches in months
	// where the two coincide (the 1st Monday is never the 15th; the last Monday is the 22nd
	// only in a 28-day February), which depends on the start month and the interval.
	if recurrence.Type == 3 && recurrence.WeeklyDays == "" &&
		recurrence.MonthlyWeek != 0 && recurrence.MonthlyWeekDay != 0 && recurrence.MonthlyDay != 0 &&
		!monthlyWeekCanMatchDay(startTime, recurrence.RepeatInterval,
			recurrence.MonthlyWeek, recurrence.MonthlyWeekDay, recurrence.MonthlyDay) {
		return nil, fmt.Errorf("invalid monthly recurrence: monthly_week %d never falls on monthly_day %d at repeat_interval %d",
			recurrence.MonthlyWeek, recurrence.MonthlyDay, recurrence.RepeatInterval)
	}

	set := rrule.Set{}
	r, err := rrule.StrToRRule(rruleString)
	if err != nil {
		return nil, err
	}
	r.DTStart(startTime)
	set.RRule(r)

	// Use the lazy iterator to bound both the CPU work and the allocation. set.All() materialises
	// the entire series into a slice before returning — a KV-supplied DTSTART in year 0001 with
	// UNTIL=now+10y still produces ~740k time.Time values from set.All() even after the RRULE
	// clamps. The iterator stops after maxOccurrenceCount calls, so work is O(maxOccurrenceCount)
	// regardless of DTSTART age or the RRULE terminal — provided the rule yields. A rule that
	// never matches walks to rrule-go's MAXYEAR in one call; getRRule rejects the field values
	// that produce such rules and CalculateOccurrences bounds the remainder with expansionBudget.
	next := set.Iterator()
	out := make([]time.Time, 0, maxOccurrenceCount)
	for len(out) < maxOccurrenceCount {
		t, ok := next()
		if !ok {
			break
		}
		out = append(out, t)
	}
	return out, nil
}

// getRRule returns the recurrence rule for a meeting recurrence as a string
func (c *OccurrenceCalculator) getRRule(reccurrence *models.ZoomMeetingRecurrence, endTime *time.Time) (string, error) {
	var rrule strings.Builder

	if reccurrence.Type < 1 || reccurrence.Type > 3 {
		return "", fmt.Errorf("invalid recurrence type: %d", reccurrence.Type)
	}

	fmt.Fprintf(&rrule, "FREQ=%s;", strings.ToUpper(typeName[reccurrence.Type-1]))
	rrule.WriteString("WKST=SU;")

	if reccurrence.RepeatInterval < 0 {
		return "", fmt.Errorf("invalid repeat_interval %d: must be non-negative", reccurrence.RepeatInterval)
	}
	if reccurrence.RepeatInterval > 99 {
		return "", fmt.Errorf("invalid repeat_interval %d: must be 99 or less", reccurrence.RepeatInterval)
	}
	if reccurrence.RepeatInterval != 0 {
		fmt.Fprintf(&rrule, "INTERVAL=%d;", reccurrence.RepeatInterval)
	}

	if reccurrence.WeeklyDays != "" {
		s, err := parseByDay(reccurrence.WeeklyDays)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&rrule, "BYDAY=%s;", s)
	} else if reccurrence.MonthlyWeek != 0 && reccurrence.MonthlyWeekDay != 0 {
		if reccurrence.MonthlyWeekDay < 1 || reccurrence.MonthlyWeekDay > 7 {
			return "", fmt.Errorf("invalid monthly_week_day %d: must be 1–7", reccurrence.MonthlyWeekDay)
		}
		// rrule-go only honours the nth prefix for monthly rules (it is dropped for DAILY/WEEKLY).
		// There, Zoom's domain is -1 (last week) or 1–4. Other values either never match (e.g. a
		// 5th weekday in a month visited only in non-leap Februaries, or |n| > 5) or panic in
		// rrule-go (large |n| indexes past the weekday mask).
		if reccurrence.Type == 3 {
			if reccurrence.MonthlyWeek < -1 || reccurrence.MonthlyWeek > 4 {
				return "", fmt.Errorf("invalid monthly_week %d: must be -1 or 1–4", reccurrence.MonthlyWeek)
			}
		}
		fmt.Fprintf(&rrule, "BYDAY=%d%s;", reccurrence.MonthlyWeek, weekdaysABBRV[reccurrence.MonthlyWeekDay-1])
	}

	if reccurrence.MonthlyDay != 0 {
		if reccurrence.MonthlyDay < 1 || reccurrence.MonthlyDay > 31 {
			return "", fmt.Errorf("invalid monthly_day %d: must be 1–31", reccurrence.MonthlyDay)
		}
		switch reccurrence.MonthlyDay {
		case 29:
			rrule.WriteString("BYMONTHDAY=28,29;BYSETPOS=-1;") // fall back to the 28th on months with 28 days if recurrence set to every 29th
		case 30:
			rrule.WriteString("BYMONTHDAY=28,29,30;BYSETPOS=-1;")
		case 31:
			rrule.WriteString("BYMONTHDAY=28,29,30,31;BYSETPOS=-1;")
		default:
			fmt.Fprintf(&rrule, "BYMONTHDAY=%d;", reccurrence.MonthlyDay)
		}
	}

	if endTime != nil {
		fmt.Fprintf(&rrule, "UNTIL=%s;", endTime.Format("20060102T150405Z"))
	} else {
		// Use a local copy to avoid mutating the caller's recurrence object
		endTimes := reccurrence.EndTimes
		if reccurrence.EndDateTime != "" {
			endTimes = 0
			t, err := time.Parse(time.RFC3339, reccurrence.EndDateTime)
			if err != nil {
				return "", fmt.Errorf("failed to parse recurrence end_date_time %s: %w", reccurrence.EndDateTime, err)
			}
			// Clamp UNTIL to prevent a far-future KV-supplied end_date_time from
			// causing set.All() to materialise millions of occurrences.
			if horizon := time.Now().Add(maxOccurrenceHorizon); t.After(horizon) {
				t = horizon
			}
			fmt.Fprintf(&rrule, "UNTIL=%s;", t.Format("20060102T150405Z"))
		}

		// Treat negative end_times as "no terminal": rrule-go normalises COUNT=-N to Count=0
		// (no count terminal), which would remove the cap entirely. Clamp to 0 so the value
		// falls through to the default COUNT branch below.
		if endTimes < 0 {
			endTimes = 0
		}
		if endTimes != 0 {
			// Clamp COUNT to prevent a large KV-supplied end_times from causing
			// set.All() to materialise billions of occurrences.
			if endTimes > maxOccurrenceCount {
				endTimes = maxOccurrenceCount
			}
			fmt.Fprintf(&rrule, "COUNT=%d;", endTimes)
		} else if reccurrence.EndDateTime == "" {
			// No terminal condition — add a safety cap to prevent set.All() from
			// generating an unbounded sequence and exhausting memory.
			fmt.Fprintf(&rrule, "COUNT=%d;", maxOccurrenceCount)
		}
	}

	return strings.TrimSuffix(rrule.String(), ";"), nil
}

// monthlyWeekCanMatchDay reports whether a monthly rule starting in start's month and repeating
// every interval months ever has its nth weekday (week -1 or 1–4; weekday 1=Sunday … 7=Saturday)
// fall on the day set getRRule emits for day (1–31; 29–31 expand to 28..day with BYSETPOS=-1).
// The Gregorian calendar, weekdays included, repeats every 4800 months, so the months the rule
// visits repeat within 4800 steps and the walk is bounded. Like rrule-go, it ignores a match in the
// start month before the start day, and it only counts matches rrule-go would yield: up to year
// 9999 (MAXYEAR) and, since getRRule sets no UNTIL alongside COUNT, up to DTSTART plus the longest
// time.Duration (about 292 years), which rrule-go uses as the default UNTIL.
func monthlyWeekCanMatchDay(start time.Time, interval, week, weekday, day int) bool {
	interval = max(interval, 1)
	horizon := start.Add(time.Duration(math.MaxInt64))
	year, month, startDay := start.Date()
	for k := range 4800 {
		first := time.Date(year, month+time.Month(k*interval), 1, 0, 0, 0, 0, time.UTC)
		if first.Year() > 9999 || first.After(horizon) {
			return false
		}
		monthLen := first.AddDate(0, 1, -1).Day()
		firstMatch := 1 + (weekday-1-int(first.Weekday())+7)%7
		nth := firstMatch + 7*(week-1)
		if week == -1 {
			nth = firstMatch + 7*((monthLen-firstMatch)/7)
		}
		lo, hi := day, day
		if day > 28 {
			lo, hi = 28, min(day, monthLen)
		}
		if nth >= lo && nth <= hi && (k > 0 || nth >= startDay) {
			match := time.Date(first.Year(), first.Month(), nth,
				start.Hour(), start.Minute(), start.Second(), 0, start.Location())
			return !match.After(horizon)
		}
	}
	return false
}

// dailyByDayWeekdays returns the weekdays (1=Sunday … 7=Saturday) a daily recurrence filters
// on via BYDAY, mirroring getRRule (nth prefixes are ignored by rrule-go for DAILY), or nil.
func dailyByDayWeekdays(recurrence *models.ZoomMeetingRecurrence) []int {
	if recurrence.Type != 1 {
		return nil
	}
	if recurrence.WeeklyDays == "" {
		if recurrence.MonthlyWeek != 0 && recurrence.MonthlyWeekDay >= 1 && recurrence.MonthlyWeekDay <= 7 {
			return []int{recurrence.MonthlyWeekDay}
		}
		return nil
	}
	var days []int
	for _, item := range strings.Split(recurrence.WeeklyDays, ",") {
		if n, err := strconv.Atoi(item); err == nil && n >= 1 && n <= 7 {
			days = append(days, n)
		}
	}
	return days
}

// parseByDay takes a list of weekdays as a string and returns the list of
// abbreviations as a string where 1 is Sunday and 7 is Saturday
// (e.g. "2,3,6" -> "MO,TU,FR")
func parseByDay(days string) (string, error) {
	stringSlice := strings.Split(days, ",")
	var weekdays strings.Builder
	var hasWritten bool
	for _, item := range stringSlice {
		weekdayNum, err := strconv.Atoi(item)
		if err != nil {
			return "", err
		}
		// A weekday can only be 1-7. Skip numbers that are not in this range.
		if weekdayNum < 1 || weekdayNum > 7 {
			continue
		}
		if hasWritten {
			weekdays.WriteString(",")
		}
		weekdays.WriteString(weekdaysABBRV[weekdayNum-1])
		hasWritten = true
	}
	return weekdays.String(), nil
}

// occurrenceOverrideInfo resolves a single-occurrence override's OldOccurrenceID into the
// frontend-facing shape, or nil if it can't be parsed -- a decorative field, so a malformed
// OldOccurrenceID shouldn't fail the occurrence itself, just go without this annotation.
func occurrenceOverrideInfo(ctx context.Context, uo models.UpdatedOccurrence, logger *slog.Logger) *models.OccurrenceOverrideInfo {
	// A single update that keeps the same ID only changed the title, description or duration --
	// the occurrence itself was never moved, so there is nothing to annotate. Without this check
	// every single-occurrence edit would be flagged, and a consumer showing "moved from X to Y"
	// would say "moved from 10:00 to 10:00".
	if uo.OldOccurrenceID == uo.NewOccurrenceID {
		return nil
	}
	oldUnix, err := strconv.ParseInt(uo.OldOccurrenceID, 10, 64)
	if err != nil {
		logger.DebugContext(ctx, "failed to parse OldOccurrenceID for override info, omitting",
			"old_occurrence_id", uo.OldOccurrenceID)
		return nil
	}
	return &models.OccurrenceOverrideInfo{
		OriginalOccurrenceID: uo.OldOccurrenceID,
		OriginalStartTime:    time.Unix(oldUnix, 0).UTC().Format(time.RFC3339),
	}
}
