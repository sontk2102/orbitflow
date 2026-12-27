package main

import (
	"flag"
	"time"
)

type options struct {
	base         string
	email        string
	password     string
	delayMS      int
	pidMap       map[string]string
	containerMap map[string]string
	timeout      time.Duration
}

func parseOptions() options {
	var o options
	flag.StringVar(&o.base, "base", "http://localhost:8080", "API base URL")
	flag.StringVar(&o.email, "email", "", "login email (default ORBITFLOW_EMAIL or demo)")
	flag.StringVar(&o.password, "password", "", "login password (default ORBITFLOW_PASSWORD)")
	flag.IntVar(&o.delayMS, "delay-ms", 12000, "delay task duration; must exceed lease reclaim time")
	pidMapFlag := flag.String("pid-map", "", "worker-name-prefix=pid,... to SIGKILL")
	containerMapFlag := flag.String("container-map", "", "hostname-prefix=container,... to docker kill")
	flag.DurationVar(&o.timeout, "timeout", 3*time.Minute, "overall timeout")
	flag.Parse()

	o.pidMap = parseMap(*pidMapFlag)
	o.containerMap = parseMap(*containerMapFlag)
	if len(o.pidMap) == 0 && len(o.containerMap) == 0 {
		fatalf("cần -pid-map hoặc -container-map để biết giết worker nào")
	}
	return o
}
