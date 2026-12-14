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

// pairSet is the set of (past meeting, username) pairs listed in a -pairs-file, each with the
// line it came from. It remembers which of them were re-put so the run can report the ones that
// never were, by line number: the file holds usernames, which must not reach the logs.
type pairSet struct {
	wanted  map[pairKey]int // value: 1-based line number in the file
	matched map[pairKey]struct{}
	// lookupFailed holds pairs for which any document had a cross-reference lookup error. They
	// stay unmatched whichever order their documents arrive in, since a record may be unfound.
	lookupFailed map[pairKey]struct{}
}

// unmatchedPair is a listed pair that was never re-put, identified without its username.
type unmatchedPair struct {
	pastMeetingID string
	line          int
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
	set := &pairSet{wanted: map[pairKey]int{}, matched: map[pairKey]struct{}{}, lookupFailed: map[pairKey]struct{}{}}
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
		key := pairKey{meetingID, username}
		if _, dup := set.wanted[key]; !dup {
			set.wanted[key] = lineNo
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read pairs: %w", err)
	}
	if len(set.wanted) == 0 {
		return nil, fmt.Errorf("no pairs listed")
	}
	return set, nil
}

// find reports whether the pair is listed, returning its key.
func (p *pairSet) find(pastMeetingID, username string) (pairKey, bool) {
	key := pairKey{pastMeetingID, normalizeUsername(username)}
	_, ok := p.wanted[key]
	return key, ok
}

// markMatched records that the pair's records were resolved and handled.
func (p *pairSet) markMatched(key pairKey) {
	p.matched[key] = struct{}{}
}

// markLookupFailed records that a cross-reference lookup for the pair failed.
func (p *pairSet) markLookupFailed(key pairKey) {
	p.lookupFailed[key] = struct{}{}
}

// unmatched returns the listed pairs that were never handled, ordered by line.
func (p *pairSet) unmatched() []unmatchedPair {
	var out []unmatchedPair
	for key, line := range p.wanted {
		_, matched := p.matched[key]
		_, lookupFailed := p.lookupFailed[key]
		if !matched || lookupFailed {
			out = append(out, unmatchedPair{key.pastMeetingID, line})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].line < out[j].line })
	return out
}
