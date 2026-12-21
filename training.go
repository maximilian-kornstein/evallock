package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type trainingReport struct {
	Version, Step, Checks, Monitored int
	Run, State                       string
	Updated                          int64
	Speed                            *float64 `json:"steps_per_second"`
	Projection                       *float64 `json:"projected_seconds"`
	Issues                           []string
}

func (p project) training() (*trainingReport, error) {
	path := filepath.Join(p.root, ".evallock", "run.json")
	real, e := resolve(path)
	if e != nil || relative(p.root, real) != ".evallock/run.json" {
		return nil, fmt.Errorf("redirected training report")
	}
	if _, e = os.Lstat(path); os.IsNotExist(e) {
		return nil, nil
	}
	b, e := source(path)
	var r trainingReport
	if e != nil || json.Unmarshal(b, &r) != nil || r.Version != 1 || !regexp.MustCompile("^[a-f0-9]{16}$").MatchString(r.Run) || r.Updated <= 0 || r.Updated > time.Now().Unix()+60 || r.Step < 0 || r.Checks < 0 || r.Monitored < 0 {
		return nil, fmt.Errorf("invalid training report")
	}
	switch r.State {
	case "COMPLETE":
		if r.Checks < 3 || r.Monitored == 0 || r.Step < r.Checks || len(r.Issues) > 0 {
			return nil, fmt.Errorf("incomplete training evidence")
		}
	case "RUNNING", "REVIEW", "UNVERIFIED":
	default:
		return nil, fmt.Errorf("unknown training state")
	}
	return &r, nil
}
func (p project) showTraining(required string) error {
	r, e := p.training()
	if e != nil || r == nil {
		if e != nil {
			fmt.Println("UNVERIFIED ·", e)
		}
		if required != "" {
			return fmt.Errorf("training report unavailable")
		}
		return nil
	}
	fmt.Printf("Training %s · %s · %d updates · %d checks · %d tensors · %s", r.Run, r.State, r.Step, r.Checks, r.Monitored, time.Unix(r.Updated, 0).UTC().Format(time.RFC3339))
	if r.Speed != nil {
		fmt.Printf(" · %.2f steps/s", *r.Speed)
	}
	if r.Projection != nil {
		fmt.Printf(" · %.1f min projected", *r.Projection/60)
	}
	fmt.Println()
	for i, s := range r.Issues {
		if i >= 3 {
			break
		}
		fmt.Printf("REVIEW  %q\n", s)
	}
	if required != "" && (required != r.Run || r.State != "COMPLETE") {
		return fmt.Errorf("requested training run is missing, incomplete or flagged")
	}
	return nil
}
