package command

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/ramilS/faultline/internal/platform/config"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
)

type fakeRetentionChecker struct {
	drifts []storagepostgres.RetentionDrift
	err    error
}

func (checker fakeRetentionChecker) Drift(context.Context, []storagepostgres.RetentionPolicy) ([]storagepostgres.RetentionDrift, error) {
	return checker.drifts, checker.err
}

func TestWarnRetentionDrift(t *testing.T) {
	cases := map[string]struct {
		checker retentionChecker
		want    string
	}{
		"matching policies stay quiet": {fakeRetentionChecker{}, ""},
		"changed policy names the command": {
			fakeRetentionChecker{drifts: []storagepostgres.RetentionDrift{{Hypertable: "events", Current: "30 days", Days: 14}}},
			"faultline: retention: events retention is 30 days in the database but 14 days are configured; run \"faultline migrate up\" to apply it\n",
		},
		"missing policy": {
			fakeRetentionChecker{drifts: []storagepostgres.RetentionDrift{{Hypertable: "spans", Days: 7}}},
			"faultline: retention: spans retention is unset in the database but 7 days are configured; run \"faultline migrate up\" to apply it\n",
		},
		"failed check is reported": {fakeRetentionChecker{err: errors.New("connection refused")}, "faultline: retention: connection refused\n"},
		"no checker":               {nil, ""},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer

			warnRetentionDrift(t.Context(), &runtimeDatabase{Retention: testCase.checker}, config.RetentionConfig{EventDays: 14, SpanDays: 7}, &stderr)

			if stderr.String() != testCase.want {
				t.Fatalf("stderr = %q, want %q", stderr.String(), testCase.want)
			}
		})
	}
}
