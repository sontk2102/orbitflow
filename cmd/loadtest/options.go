package main

import (
	"flag"
	"time"
)

type options struct {
	base        string
	email       string
	password    string
	scenario    string
	runs        int
	concurrency int
	fanout      int
	task        string
	delayMS     int
	iterations  int
	timeout     time.Duration
	label       string
}

func parseOptions() options {
	var o options
	flag.StringVar(&o.base, "base", "http://localhost:8080", "API base URL")
	flag.StringVar(&o.email, "email", "", "login email (default ORBITFLOW_EMAIL or demo)")
	flag.StringVar(&o.password, "password", "", "login password (default ORBITFLOW_PASSWORD)")
	flag.StringVar(&o.scenario, "scenario", "single", "single | fanout | idem")
	flag.IntVar(&o.runs, "runs", 200, "number of trigger requests")
	flag.IntVar(&o.concurrency, "concurrency", 16, "concurrent trigger clients")
	flag.IntVar(&o.fanout, "fanout", 8, "parallel branches for fanout scenario")
	flag.StringVar(&o.task, "task", "echo", "echo | compute_hash | delay")
	flag.IntVar(&o.delayMS, "delay-ms", 100, "delay task duration")
	flag.IntVar(&o.iterations, "iterations", 50000, "compute_hash iterations")
	flag.DurationVar(&o.timeout, "timeout", 5*time.Minute, "wait-for-completion timeout")
	flag.StringVar(&o.label, "label", "", "free-form label copied into the JSON summary")
	flag.Parse()

	if o.scenario != "single" && o.scenario != "fanout" && o.scenario != "idem" {
		fatalf("scenario không hợp lệ: %s", o.scenario)
	}
	if o.runs < 1 || o.runs > 2000 {
		fatalf("-runs phải trong 1..2000 (giới hạn list runs của API)")
	}
	if o.concurrency < 1 {
		fatalf("-concurrency phải >= 1")
	}
	return o
}
