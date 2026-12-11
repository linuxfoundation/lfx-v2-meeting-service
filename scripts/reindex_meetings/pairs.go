// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// pairKey identifies one participant of one past meeting.
type pairKey struct {
	pastMeetingID string
	username      string
}

// pairSet is the set of (past meeting, username) pairs listed in a -pairs-file. It remembers
// which of them matched an indexed document so the run can report the ones that never did.
type pairSet struct {
	wanted  map[pairKey]struct{}
	matched map[pairKey]struct{}
}

// normalizeUsername strips the auth0| prefix that some indexed documents carry, matching how
// resolveParticipantKeys builds its cross-reference keys.
func normalizeUsername(username string) string {
	return strings.TrimPrefix(strings.TrimSpace(username), "auth0|")
}

// parsePairs reads one "past_meeting_id,username" pair per line. Blank lines and lines
// starting with # are ignored. A malformed line fails the whole file, so a typo cannot
// silently shrink the run.
func parsePairs(r io.Reader) (*pairSet, error) {
	set := &pairSet{wanted: map[pairKey]struct{}{}, matched: map[pairKey]struct{}{}}
	scanner := bufio.NewScanner(r)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		meetingID, username, ok := strings.Cut(line, ",")
		meetingID = strings.TrimSpace(meetingID)
		username = normalizeUsername(username)
		if !ok || meetingID == "" || username == "" || strings.Contains(username, ",") {
			return nil, fmt.Errorf("line %d: want \"past_meeting_id,username\"", lineNo)
		}
		set.wanted[pairKey{meetingID, username}] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read pairs: %w", err)
	}
	if len(set.wanted) == 0 {
		return nil, fmt.Errorf("no pairs listed")
	}
	return set, nil
}

// match reports whether the pair is listed, and records that it was found in the index.
func (p *pairSet) match(pastMeetingID, username string) bool {
	key := pairKey{pastMeetingID, normalizeUsername(username)}
	if _, ok := p.wanted[key]; !ok {
		return false
	}
	p.matched[key] = struct{}{}
	return true
}

// unmatched returns the listed pairs that no indexed document matched, sorted.
func (p *pairSet) unmatched() []pairKey {
	var out []pairKey
	for key := range p.wanted {
		if _, ok := p.matched[key]; !ok {
			out = append(out, key)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].pastMeetingID != out[j].pastMeetingID {
			return out[i].pastMeetingID < out[j].pastMeetingID
		}
		return out[i].username < out[j].username
	})
	return out
}
