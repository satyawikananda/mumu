package main

import "testing"

func TestRejectInvalidFixtureOptions(t *testing.T) {
	for _, opts := range []options{
		{resolution: 480, rate: 30, port: 18765, seconds: 30},
		{resolution: 720, rate: 24, port: 18765, seconds: 30},
		{resolution: 720, rate: 30, port: 80, seconds: 30},
		{resolution: 1080, rate: 60, port: 65536, seconds: 30},
		{resolution: 720, rate: 30, port: 18765, seconds: 3601},
		{resolution: 720, rate: 30, port: 18765, seconds: 0},
	} {
		if err := run(opts); err == nil {
			t.Fatalf("invalid options accepted: %+v", opts)
		}
	}
}
