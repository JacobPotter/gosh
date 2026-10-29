package main

import "testing"

func TestReapAndPrintJobs(t *testing.T) {
	tests := []struct {
		name          string
		jobs          []job
		want          string
		wantRemaining []int
	}{
		{
			name:          "no jobs",
			jobs:          nil,
			want:          "",
			wantRemaining: nil,
		},
		{
			name: "all running prints Running status for all jobs and keeps all jobs",
			jobs: []job{
				{commands: []Command{{name: "detached"}}, pid: 42, jobNum: 1},
				{commands: []Command{{name: "sleep"}}, pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Running", 24) + "detached \n" +
				"[2]+ " + padString("Running", 24) + "sleep \n",
			wantRemaining: []int{1, 2},
		},
		{
			name: "single finished job prints Done and prunes",
			jobs: []job{
				{commands: []Command{{name: "true", args: []string{"arg1"}}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
			},
			want:          "[1]+ " + padString("Done", 24) + "true arg1 \n",
			wantRemaining: nil,
		},
		{
			name: "first finished and second running prints both with markers",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Done", 24) + "first \n" +
				"[2]+ " + padString("Running", 24) + "second \n",
			wantRemaining: []int{2},
		},
		{
			name: "second finished and first running prints both with markers",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: finishedCmd(t)},
			},
			want: "[1]- " + padString("Running", 24) + "first \n" +
				"[2]+ " + padString("Done", 24) + "second \n",
			wantRemaining: []int{1},
		},
		{
			name: "three jobs with middle finished prints all with markers and preserves order",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: finishedCmd(t)},
				{commands: []Command{{name: "third"}}, pid: 44, jobNum: 3, cmd: runningCmd(t)},
			},
			want: "[1]  " + padString("Running", 24) + "first \n" +
				"[2]- " + padString("Done", 24) + "second \n" +
				"[3]+ " + padString("Running", 24) + "third \n",
			wantRemaining: []int{1, 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shell := &Shell{jobs: tt.jobs}
			if got := shell.formatJobs(true); got != tt.want {
				t.Errorf("formatJobs() output = %q, want %q", got, tt.want)
			}
			if got := jobNums(shell.jobs); !equalInts(got, tt.wantRemaining) {
				t.Errorf("remaining shell.jobs = %v, want %v", got, tt.wantRemaining)
			}
		})
	}
}
