package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"

	"kartsim-mobile/server-local/internal/store"
)

var (
	trackPattern     = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
	requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
)

type settleRequest struct {
	TrackID      string      `json:"trackId"`
	ElapsedMs    int64       `json:"elapsedMs"`
	RequestID    string      `json:"requestId"`
	Mode         string      `json:"mode"`
	Speed        int         `json:"speed"`
	Booster      int         `json:"booster"`
	Kart         *store.Kart `json:"kart"`
	CrashCount   int         `json:"crashCount"`
	BoosterCount int         `json:"boosterCount"`
}

func (a *API) trackAllowed(id string) bool {
	if !trackPattern.MatchString(id) {
		return false
	}
	return len(a.cfg.Tracks) == 0 || a.cfg.Tracks[id]
}

// settle is POST /api/timeattack/settle for practice runs. Ranked runs need
// an entry fee, an online board and replay upload; offline they answer 409
// NO_RANKED_ENTRY, which the client shows as "not counted in the ranking".
func (a *API) settle(w http.ResponseWriter, r *http.Request, user string) {
	var in settleRequest
	if err := readJSON(r, &in); err != nil {
		a.writeErr(w, err)
		return
	}
	rules := a.cfg.Rules
	switch {
	case !requestIDPattern.MatchString(in.RequestID):
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST_ID")
		return
	case !a.trackAllowed(in.TrackID):
		writeError(w, http.StatusBadRequest, "INVALID_TRACK")
		return
	case in.ElapsedMs < rules.MinElapsedMs || in.ElapsedMs > rules.MaxElapsedMs:
		writeError(w, http.StatusBadRequest, "INVALID_ELAPSED_MS")
		return
	case in.Mode == "ranked":
		writeError(w, http.StatusConflict, "NO_RANKED_ENTRY")
		return
	case in.Mode != "" && in.Mode != "practice", in.Speed < 0 || in.Speed > 9, in.Booster != 0 && in.Booster != 1:
		writeError(w, http.StatusBadRequest, "INVALID_SPEED_MODE")
		return
	}
	if in.CrashCount < 0 {
		in.CrashCount = 0
	}
	if in.BoosterCount < 0 {
		in.BoosterCount = 0
	}

	var response json.RawMessage
	err := a.store.Update(func(s *store.State) error {
		settleKey := key(user, in.RequestID)
		if prior := s.Settlements[settleKey]; prior != nil {
			if prior.TrackID != in.TrackID || prior.ElapsedMs != in.ElapsedMs {
				return fail(http.StatusConflict, "REQUEST_ID_CONFLICT")
			}
			response = prior.Response
			return nil
		}
		now := a.cfg.Now()
		acc := s.Accounts[user]

		trackKey := key(user, in.TrackID)
		best, had := s.TrackBest[trackKey]
		newRecord := !had || in.ElapsedMs < best
		if newRecord {
			s.TrackBest[trackKey] = in.ElapsedMs
			best = in.ElapsedMs
		}

		dayKey := key(user, now.Format("2006-01-02"))
		var exp, lucci int64
		capped := s.Daily[dayKey] >= rules.DailyRewardedRuns
		if !capped {
			s.Daily[dayKey]++
			exp, lucci = rules.FinishExp, rules.FinishLucci
			if newRecord {
				exp += rules.RecordExp
				lucci += rules.RecordLucci
			}
			acc.Exp += exp
			acc.Wallet.Lucci += lucci
		}

		mode := "practice"
		modeNewRecord := false
		var modeBest int64
		if in.Mode != "" {
			recKey := key(user, in.TrackID, in.Speed, in.Booster, mode)
			rec := s.Records[recKey]
			if rec == nil || in.ElapsedMs < rec.BestMs {
				kart := store.Kart{}
				if in.Kart != nil {
					kart = *in.Kart
				}
				rec = &store.Record{Username: user, TrackID: in.TrackID, Speed: in.Speed, Booster: in.Booster,
					Mode: mode, BestMs: in.ElapsedMs, Kart: kart, CrashCount: in.CrashCount,
					BoosterCount: in.BoosterCount, UpdatedAt: now.UnixMilli()}
				s.Records[recKey] = rec
				modeNewRecord = true
			}
			modeBest = rec.BestMs
		}

		body := map[string]any{
			"exp": exp, "lucci": lucci, "newRecord": newRecord, "capped": capped, "bestMs": best,
			"levelUps": []any{}, "summary": a.summary(acc),
		}
		if in.Mode != "" {
			body["modeBestMs"] = modeBest
			body["modeNewRecord"] = modeNewRecord
			body["rank"] = 0
			body["topTen"] = false
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		response = encoded
		s.RememberSettlement(settleKey, &store.Settlement{TrackID: in.TrackID, ElapsedMs: in.ElapsedMs, Response: encoded})
		return nil
	})
	if err != nil {
		a.writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(response, '\n'))
}

func recordBody(rec *store.Record) map[string]any {
	if rec == nil {
		return nil
	}
	return map[string]any{"bestMs": rec.BestMs, "kart": rec.Kart, "crashCount": rec.CrashCount,
		"boosterCount": rec.BoosterCount, "updatedAt": rec.UpdatedAt}
}

// ranking is GET /api/timeattack/ranking. Offline there is no ranked board,
// so rows list the practice bests of the local profiles on this device.
func (a *API) ranking(w http.ResponseWriter, r *http.Request, user string) {
	q := r.URL.Query()
	trackID := q.Get("trackId")
	speed, err1 := strconv.Atoi(q.Get("speed"))
	booster, err2 := strconv.Atoi(q.Get("booster"))
	if !a.trackAllowed(trackID) {
		writeError(w, http.StatusBadRequest, "INVALID_TRACK")
		return
	}
	if err1 != nil || err2 != nil || speed < 0 || speed > 9 || (booster != 0 && booster != 1) {
		writeError(w, http.StatusBadRequest, "INVALID_SPEED_MODE")
		return
	}
	var body map[string]any
	a.store.View(func(s *store.State) {
		var recs []*store.Record
		for _, rec := range s.Records {
			if rec.TrackID == trackID && rec.Speed == speed && rec.Booster == booster && rec.Mode == "practice" &&
				s.Accounts[rec.Username] != nil {
				recs = append(recs, rec)
			}
		}
		sort.Slice(recs, func(i, j int) bool {
			if recs[i].BestMs != recs[j].BestMs {
				return recs[i].BestMs < recs[j].BestMs
			}
			return recs[i].UpdatedAt < recs[j].UpdatedAt
		})
		rows := []map[string]any{}
		myRank := 0
		for i, rec := range recs {
			if i == 10 {
				break
			}
			acc := s.Accounts[rec.Username]
			if rec.Username == user {
				myRank = i + 1
			}
			rows = append(rows, map[string]any{"rank": i + 1, "accountId": "local:" + rec.Username,
				"nickname": acc.Nickname, "kartName": rec.Kart.Name, "bestMs": rec.BestMs,
				"updatedAt": rec.UpdatedAt, "hasReplay": false, "self": rec.Username == user})
		}
		body = map[string]any{"trackId": trackID, "speed": speed, "booster": booster, "rows": rows,
			"ranked": nil, "practice": recordBody(s.Records[key(user, trackID, speed, booster, "practice")]),
			"myRank": myRank, "fee": 0, "offline": true}
	})
	writeJSON(w, http.StatusOK, body)
}

// missions is GET /api/timeattack/missions. Training goals and duels are
// built from original game data (LIC-001), so offline answers an empty set:
// the ready screen shows no goal cards instead of an error.
func (a *API) missions(w http.ResponseWriter, r *http.Request, user string) {
	trackID := r.URL.Query().Get("trackId")
	if !a.trackAllowed(trackID) {
		writeError(w, http.StatusBadRequest, "INVALID_TRACK")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trackId": trackID, "goals": []any{}, "duel": nil, "recordGoalMs": 0})
}
