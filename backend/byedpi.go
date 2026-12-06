package backend

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultByeDPIInternalPort = 18089
	DefaultByeDPITesterPort   = 18090
	DefaultByeDPISNI          = "www.google.com"
	DefaultByeDPIStrategyID   = "win_default"
)

var defaultByeDPISNIPresets = []string{
	"www.google.com",
	"ya.ru",
	"vk.com",
	"gosuslugi.ru",
	"sberbank.ru",
	"ozon.ru",
	"rutube.ru",
	"mail.ru",
	"cloudflare.com",
	"???.google.com",
}

type rawByeDPIPreset struct {
	ID   string
	Name string
	Args string
}

// Built-in strategies: Windows default from byedpi.bat + curated strategies borrowed from
// romanvht/ByeByeDPI (app/src/main/assets/proxytest_strategies.list).
var builtinByeDPIPresets = []rawByeDPIPreset{
	{
		ID:   "win_default",
		Name: "Win Default (byedpi.bat) · Split + Disorder + TLSRec",
		Args: "--split 1 --disorder 3+s --mod-http=h,d --auto=torst --tlsrec 1+s",
	},
	{
		ID:   "bbdpi_01",
		Name: "BBDPI #01 · Fake -200 + Split/Disorder Auto",
		Args: "-s3:5:2+sm -f-200 -Qr -a1 -At,r,s -d1 -s4+sm -s8+sm -d10:3:4+sm -a1 -At,r,s -o2 -f-30 -At,r,s -Mh -r6+s -s2:7:2+sm -s16:6:3+sm -f-250 -a1 -At,r,s -s3+sm -s6+sm -s7+sm -q30+sm -a1",
	},
	{
		ID:   "bbdpi_02",
		Name: "BBDPI #02 · Disorder 3:5:3+s + TLSRec 1+s",
		Args: "-d1 -d3:5:3+s -r1+s -a1",
	},
	{
		ID:   "bbdpi_03",
		Name: "BBDPI #03 · DisOOB + Multi-Split + TLSRec Auto",
		Args: "-q2 -s4 -s3+s -r3+s -s5+s -s6+s -s7+s -s9+s -Mh,d,r -a1 -At,r,s -s2+s -r2+s -d4+s -d5+s -s6+s -s7+s -d8+s -a1",
	},
	{
		ID:   "bbdpi_04",
		Name: "BBDPI #04 · OOB + Multi-Split SNI Auto",
		Args: "-o1 -a1 -At,r,s -s1 -s5+s -s10+s -s15+s -s20+s -r1+s -a1 -At,r,s -s1 -s5+s -s10+s -s15+s -s20+s -a1",
	},
	{
		ID:   "bbdpi_05",
		Name: "BBDPI #05 · Fake SNI ({sni}) + Fake -204 Auto",
		Args: "-n {sni} -Qr -s1+sm -f-204 -a1 -At,r,s -d1 -s3+s -s5+s -a1 -At,r,s -o2 -f-43 -a1 -At,r,s -r6 -Mh -s1+s -s3+sm -a1",
	},
	{
		ID:   "bbdpi_06",
		Name: "BBDPI #06 · Fake SNI ({sni}) + Fake -205 + Split Auto",
		Args: "-n {sni} -Qr -f-205 -a1 -At,r,s -s1:3:2+sm -a1 -At,r,s -s5:8:2+sm -a1 -At,r,s -d3 -q7 -r6 -Mh -f-43 -a1",
	},
	{
		ID:   "bbdpi_07",
		Name: "BBDPI #07 · Disorder 1+s + Fake 20 + Multi-Split Auto",
		Args: "-d1+s -s50+s -a1 -At,r,s -f20 -r2+s -a1 -At,r,s -d2 -s1+s -s5+s -s10+s -s15+s -s25+s -s35+s -s50+s -s60+s -a1",
	},
	{
		ID:   "bbdpi_08",
		Name: "BBDPI #08 · OOB + Fake -1 + Fake SNI ({sni}) Auto",
		Args: "-o1 -a1 -At,r,s -f-1 -a1 -At,r,s -d1+sm -a1 -At,r,s -n {sni} -Qr -f1 -d1+sm -s2+sm -a1",
	},
	{
		ID:   "bbdpi_09",
		Name: "BBDPI #09 · Disorder + DisOOB + Cascaded Split/Disorder",
		Args: "-d1 -q2 -a1 -At,r,s -s5 -o1+s -d3+s -s6+s -d9+s -s12+s -d15+s -s20+s -d25+s -s30+s -d35+s -a1",
	},
	{
		ID:   "bbdpi_10",
		Name: "BBDPI #10 · Fake 1+nm TTL=6 + Split Mid Auto",
		Args: "-f1+nm -t6 -a1 -At,r,s -s1+sm -a1 -At,r,s -s5+sm -a1 -At,r,s -d3 -q7 -r6 -Mh -a1",
	},
	{
		ID:   "bbdpi_11",
		Name: "BBDPI #11 · Cascaded Disorder/Split (1..35+s)",
		Args: "-d1 -s1+s -d3+s -s6+s -d9+s -s12+s -d15+s -s20+s -d25+s -s30+s -d35+s -a1",
	},
	{
		ID:   "bbdpi_12",
		Name: "BBDPI #12 · Cascaded Disorder/Split (1..30+s)",
		Args: "-d1 -s1+s -d2+s -s3+s -d6+s -s12+s -d14+s -s20+s -d24+s -s30+s -a1",
	},
	{
		ID:   "bbdpi_13",
		Name: "BBDPI #13 · OOB + Fake -1 TTL=6 + TLSRec 1+s Auto",
		Args: "-o1 -a1 -At,r,s -f-1 -a1 -At,r,s -o1 -a1 -At,r,s -r1+s -f-1 -t6 -a1",
	},
	{
		ID:   "bbdpi_14",
		Name: "BBDPI #14 · Disorder 1 + Multi-Split SNI (1..30+s)",
		Args: "-d1 -s1+s -s3+s -s6+s -s9+s -s12+s -s15+s -s20+s -s30+s -a1",
	},
	{
		ID:   "bbdpi_15",
		Name: "BBDPI #15 · Disorder/Split + TTL=12 + TLSRec 6 Auto",
		Args: "-d1 -d3+s -s5+s -d6+s -s7+s -d8+s -s10+s -a1 -t12 -At,r,s -r6",
	},
	{
		ID:   "bbdpi_16",
		Name: "BBDPI #16 · Fake SNI ({sni}) + DisOOB + TTL=15",
		Args: "-q1 -f2 -q3+h -n {sni} -Qr -r1+s -t15 -a1",
	},
	{
		ID:   "bbdpi_17",
		Name: "BBDPI #17 · Fake SNI ({sni}) + OOB + Fake -4 + TLSRec 2+s",
		Args: "-n {sni} -o2 -d2:5:2+h -o50+s -f-4 -r2+s -a1",
	},
	{
		ID:   "bbdpi_18",
		Name: "BBDPI #18 · Fake -1 Rand + TLSRec 1+s + Disorder 8+s Auto",
		Args: "-f-1 -Qr -a1 -At,r,s -r1+s -d8+s -a1",
	},
	{
		ID:   "bbdpi_19",
		Name: "BBDPI #19 · TLSRec -1+s + Multi-Split/Disorder + Fake -1",
		Args: "-r-1+s -s3:7:2+sm -d16:3:1+sm -o20+sm -f300+s -f-1 -Qr -a1",
	},
	{
		ID:   "bbdpi_20",
		Name: "BBDPI #20 · OOB 2 + FakeOffset 4 + TLSRec 20+s Auto",
		Args: "-o2 -O4 -a1 -At,r,s -s5 -o1+s -r20+s -a1",
	},
	{
		ID:   "bbdpi_21",
		Name: "BBDPI #21 · Fake SNI ({sni}) + OOB + TLSRec -5+se Auto",
		Args: "-o1 -r-5+se -a1 -At,r,s -d1 -n {sni} -Qr -f-1 -a1",
	},
	{
		ID:   "bbdpi_22",
		Name: "BBDPI #22 · Minimal Fake -1 + UDP Fake",
		Args: "-f-1 -a1",
	},
	{
		ID:   "bbdpi_23",
		Name: "BBDPI #23 · Fake SNI ({sni}) + Disorder/OOB/Fake TTL=7",
		Args: "-n {sni} -Qr -d2 -o3 -f6 -d11 -f9+hm -t7 -a1",
	},
	{
		ID:   "bbdpi_24",
		Name: "BBDPI #24 · TLSRec 5+s + Split 25+s / 50+s Auto",
		Args: "-r5+s -s25+s -a1 -At,r,s -s50 -r5+s -s50+s -a1",
	},
	{
		ID:   "bbdpi_25",
		Name: "BBDPI #25 · Disorder 1/3/9/25+s + Split 6/20/30+s",
		Args: "-d1 -d3+s -s6+s -d9+s -s20+s -d25+s -s30+s -a1",
	},
	{
		ID:   "bbdpi_26",
		Name: "BBDPI #26 · Disorder 9+s + DisOOB 20+s + TTL=5 Auto",
		Args: "-d9+s -q20+s -s25+s -t5 -a1 -At,r,s -r1+s -a1",
	},
	{
		ID:   "bbdpi_27",
		Name: "BBDPI #27 · DisOOB 1+s + OOB 5+s + Split + Fake -1",
		Args: "-q1+s -o5+s -s14+s -s29+s -s30+s -f-1 -a1",
	},
	{
		ID:   "bbdpi_28",
		Name: "BBDPI #28 · Disorder + Split + OOB + TLSMinor=1 + Fake TTL=2",
		Args: "-d1 -s1+s -o2+s -r1+s -e1 -m1 -f-1 -t2 -a1",
	},
	{
		ID:   "bbdpi_29",
		Name: "BBDPI #29 · Disorder 1 + OOB 2/1 + Fake -1 + TLSRec Auto",
		Args: "-d1 -o2 -a1 -At,r,s -o1 -a1 -At,r,s -f-1 -r1+s -a1",
	},
	{
		ID:   "bbdpi_30",
		Name: "BBDPI #30 · Disorder 1/8 + Split 1/5/10/20+s",
		Args: "-d1 -s4 -d8 -s1+s -d5+s -s10+s -d20+s -a1",
	},
	{
		ID:   "bbdpi_31",
		Name: "BBDPI #31 · Fake SNI ({sni}) + Fake -1 + TLSRec 6 + TTL=4",
		Args: "-f-1 -n {sni} -Qr -r6 -t4 -a1",
	},
	{
		ID:   "bbdpi_32",
		Name: "BBDPI #32 · Disorder 5+sm + TTL=4",
		Args: "-d5+sm -t4 -a1",
	},
	{
		ID:   "bbdpi_33",
		Name: "BBDPI #33 · OOB 1 + DisOOB 1 + Fake -1 + TLSRec Auto",
		Args: "-o1 -a1 -At,r,s -q1 -a1 -At,r,s -f-1 -r1+s -a1",
	},
	{
		ID:   "bbdpi_34",
		Name: "BBDPI #34 · DisOOB 1 + OOB 1 + Fake -1 + TLSRec Auto",
		Args: "-q1 -a1 -At,r,s -o1 -a1 -At,r,s -f-1 -r1+s -a1",
	},
	{
		ID:   "bbdpi_35",
		Name: "BBDPI #35 · Split 4+s + TLSRec 9+s",
		Args: "-s4+s -r9+s -a1",
	},
	{
		ID:   "bbdpi_36",
		Name: "BBDPI #36 · OOB 1 + TLSRec 1+s + Split 1+s + Disorder 3+s",
		Args: "-o1 -r1+s -s1+s -d3+s -a1",
	},
	{
		ID:   "bbdpi_37",
		Name: "BBDPI #37 · DisOOB 1+s + OOB 5+s + Split 29+s + Fake -1",
		Args: "-q1+s -o5+s -s29+s -f-1 -a1",
	},
	{
		ID:   "bbdpi_38",
		Name: "BBDPI #38 · Fake SNI ({sni}) + TLSMinor=2 + Fake -1",
		Args: "-n {sni} -Qr -m2 -f-1 -a1",
	},
	{
		ID:   "bbdpi_39",
		Name: "BBDPI #39 · Disorder 1 + Split 1+s + TLSRec 1+s + Fake TTL=8",
		Args: "-d1 -s1+s -r1+s -f-1 -t8 -a1",
	},
	{
		ID:   "bbdpi_40",
		Name: "BBDPI #40 · OOB 1 + Fake 1+nm TTL=6 Auto",
		Args: "-o1 -a1 -At,r,s -f1+nm -t6 -a1",
	},
	{
		ID:   "bbdpi_41",
		Name: "BBDPI #41 · Fake SNI ({sni}) + Fake -1 + TLSRec 1+s",
		Args: "-n {sni} -Qr -f-1 -r1+s -a1",
	},
	{
		ID:   "bbdpi_42",
		Name: "BBDPI #42 · Fake SNI ({sni}) + Disorder 1 + Fake -1",
		Args: "-n {sni} -Qr -d1 -f-1 -a1",
	},
	{
		ID:   "bbdpi_43",
		Name: "BBDPI #43 · Split 1 + Disorder 3+s + TLSRec 1+s Auto",
		Args: "-s1 -d3+s -a1 -At,r,s -r1+s -a1",
	},
	{
		ID:   "bbdpi_44",
		Name: "BBDPI #44 · Fake SNI ({sni}) + Fake -1 TTL=8",
		Args: "-f-1 -t8 -n {sni} -a1",
	},
	{
		ID:   "bbdpi_46",
		Name: "BBDPI #45 · Fake SNI ({sni}) + Fake 64+se TTL=5",
		Args: "-f64+se -n {sni} -t5 -a1",
	},
	{
		ID:   "bbdpi_47",
		Name: "BBDPI #46 · OOB 1 + Disorder 1 Auto",
		Args: "-o1 -a1 -At,r,s -d1 -a1",
	},
	{
		ID:   "bbdpi_48",
		Name: "BBDPI #47 · Disorder 1+s + TLSRec 6",
		Args: "-d1+s -r6 -a1",
	},
	{
		ID:   "bbdpi_49",
		Name: "BBDPI #48 · TLSRec 8 + OOB 2 + Split 7 + DisOOB 4+s",
		Args: "-r8 -o2 -s7 -q4+s -a1",
	},
	{
		ID:   "bbdpi_50",
		Name: "BBDPI #49 · OOB 1 + Fake -1 + TLSRec -5+se",
		Args: "-o1 -f-1 -r-5+se -a1",
	},
	{
		ID:   "bbdpi_51",
		Name: "BBDPI #50 · OOB 2 + Disorder 6+s + DisOOB 5+hm",
		Args: "-o2 -d6+s -q5+hm -a1",
	},
	{
		ID:   "bbdpi_52",
		Name: "BBDPI #51 · Split 5+s / 35+s + TLSMinor=3",
		Args: "-s5+s -s35+s -m3 -a1",
	},
	{
		ID:   "bbdpi_53",
		Name: "BBDPI #52 · Fake -1+sm TTL=7 + TLSMinor=2",
		Args: "-f-1+sm -t7 -m2 -a1",
	},
	{
		ID:   "bbdpi_54",
		Name: "BBDPI #53 · OOB 1 + TLSRec -5+se",
		Args: "-o1 -r-5+se -a1",
	},
	{
		ID:   "bbdpi_55",
		Name: "BBDPI #54 · OOB 1+s + Disorder 3+s",
		Args: "-o1+s -d3+s -a1",
	},
	{
		ID:   "bbdpi_56",
		Name: "BBDPI #55 · OOB 1 + Split 4 / 6",
		Args: "-o1 -s4 -s6 -a1",
	},
	{
		ID:   "bbdpi_57",
		Name: "BBDPI #56 · DisOOB 1 + TLSRec 25+s",
		Args: "-q1 -r25+s -a1",
	},
	{
		ID:   "bbdpi_58",
		Name: "BBDPI #57 · Disorder 1 + Split 3+s",
		Args: "-d1 -s3+s -a1",
	},
	{
		ID:   "bbdpi_59",
		Name: "BBDPI #58 · OOB 3 + Disorder 7",
		Args: "-o3 -d7 -a1",
	},
	{
		ID:   "bbdpi_60",
		Name: "BBDPI #59 · Minimal Disorder 7 + UDP Fake",
		Args: "-d7 -a1",
	},
}

func normalizeByeDPISNI(sni string) string {
	sni = strings.TrimSpace(sni)
	sni = strings.Trim(sni, "\"'")
	if sni == "" {
		return DefaultByeDPISNI
	}
	return sni
}

func buildByeDPISNIList(s AppSettings) []string {
	removed := make(map[string]bool, len(s.ByeDPIRemovedSNIs))
	for _, r := range s.ByeDPIRemovedSNIs {
		v := strings.ToLower(strings.TrimSpace(r))
		if v != "" {
			removed[v] = true
		}
	}

	seen := make(map[string]bool)
	var out []string
	add := func(raw string) {
		v := strings.TrimSpace(strings.Trim(raw, "\"'"))
		if v == "" {
			return
		}
		key := strings.ToLower(v)
		if removed[key] || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, v)
	}

	for _, preset := range defaultByeDPISNIPresets {
		add(preset)
	}
	for _, custom := range s.ByeDPICustomSNIs {
		add(custom)
	}
	if cur := strings.TrimSpace(s.ByeDPISNI); cur != "" {
		add(cur)
	}
	if len(out) == 0 {
		out = append(out, DefaultByeDPISNI)
	}
	return out
}

func resolveByeDPISystemProxySetting(s AppSettings) bool {
	if s.ByeDPISystemProxy == nil {
		return true
	}
	return *s.ByeDPISystemProxy
}

func strategyUsesSNI(args string) bool {
	lower := strings.ToLower(args)
	return strings.Contains(lower, "{sni}") || strings.Contains(lower, "%s") || strings.Contains(lower, "-n ") || strings.Contains(lower, "--fake-sni")
}

// normalizeByeDPIStrategyKey returns a canonical Windows-sanitized string with the {sni} placeholder
// preserved, allowing exact deduplication when syncing strategies from romanvht/ByeByeDPI.
func normalizeByeDPIStrategyKey(rawArgs string) string {
	tokens := SanitizeByeDPIArgsForWindows(rawArgs, "{sni}")
	return strings.ToLower(strings.Join(tokens, " "))
}

func describeSyncedByeDPIArgs(args string, num int) string {
	var parts []string
	if strategyUsesSNI(args) {
		parts = append(parts, "Fake SNI ({sni})")
	}
	lower := strings.ToLower(args)
	if strings.Contains(lower, "-o") || strings.Contains(lower, "--oob") {
		parts = append(parts, "OOB")
	}
	if strings.Contains(lower, "-q") || strings.Contains(lower, "--disoob") {
		parts = append(parts, "DisOOB")
	}
	if strings.Contains(lower, "-d") || strings.Contains(lower, "--disorder") {
		parts = append(parts, "Disorder")
	}
	if strings.Contains(lower, "-s") || strings.Contains(lower, "--split") {
		parts = append(parts, "Split")
	}
	if strings.Contains(lower, "-f") || strings.Contains(lower, "--fake") {
		parts = append(parts, "Fake")
	}
	if strings.Contains(lower, "-r") || strings.Contains(lower, "--tlsrec") {
		parts = append(parts, "TLSRec")
	}
	if len(parts) == 0 {
		parts = append(parts, "Custom Desync")
	}
	return fmt.Sprintf("BBDPI Sync #%02d · %s", num, strings.Join(parts, " + "))
}

func buildByeDPIStrategyList(custom, synced []ByeDPICustomStrategy) []ByeDPIStrategyPreset {
	out := make([]ByeDPIStrategyPreset, 0, len(builtinByeDPIPresets)+len(custom)+len(synced))
	for _, c := range custom {
		id := strings.TrimSpace(c.ID)
		name := strings.TrimSpace(c.Name)
		args := strings.TrimSpace(c.Args)
		if id == "" || args == "" {
			continue
		}
		if name == "" {
			name = "Своя · " + id
		}
		out = append(out, ByeDPIStrategyPreset{
			ID:      id,
			Name:    name,
			Args:    args,
			UsesSNI: strategyUsesSNI(args),
			Custom:  true,
		})
	}
	for _, p := range builtinByeDPIPresets {
		out = append(out, ByeDPIStrategyPreset{
			ID:      p.ID,
			Name:    p.Name,
			Args:    p.Args,
			UsesSNI: strategyUsesSNI(p.Args),
			Custom:  false,
		})
	}
	for _, sc := range synced {
		id := strings.TrimSpace(sc.ID)
		name := strings.TrimSpace(sc.Name)
		args := strings.TrimSpace(sc.Args)
		if id == "" || args == "" {
			continue
		}
		if name == "" {
			name = "BBDPI Sync · " + id
		}
		out = append(out, ByeDPIStrategyPreset{
			ID:      id,
			Name:    name,
			Args:    args,
			UsesSNI: strategyUsesSNI(args),
			Synced:  true,
		})
	}
	return out
}

func pickByeDPIStrategy(strategies []ByeDPIStrategyPreset, preferred string) ByeDPIStrategyPreset {
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		for _, s := range strategies {
			if strings.EqualFold(s.ID, preferred) || strings.EqualFold(s.Name, preferred) {
				return s
			}
		}
	}
	if len(strategies) > 0 {
		for _, s := range strategies {
			if s.ID == DefaultByeDPIStrategyID {
				return s
			}
		}
		return strategies[0]
	}
	return ByeDPIStrategyPreset{
		ID:   DefaultByeDPIStrategyID,
		Name: builtinByeDPIPresets[0].Name,
		Args: builtinByeDPIPresets[0].Args,
	}
}

func cleanByeDPIAutoDetectValue(val string) string {
	var valid []string
	seen := make(map[string]bool)
	for _, item := range strings.Split(val, ",") {
		t := strings.TrimSpace(item)
		switch t {
		case "t", "torst", "r", "redirect", "a", "s", "ssl_err", "n", "none":
			// ciadpi.exe main.c switch(*end) checks first char: 't', 'r', 'a', 's', 'n'
			ch := string(t[0])
			if !seen[ch] {
				seen[ch] = true
				valid = append(valid, ch)
			}
		}
	}
	if len(valid) == 0 {
		return "t,r,s"
	}
	return strings.Join(valid, ",")
}

func cleanByeDPITimeoutValue(val string) string {
	val = strings.TrimSpace(val)
	if n, err := strconv.Atoi(val); err == nil && n > 0 {
		return strconv.Itoa(n)
	}
	if f, err := strconv.ParseFloat(val, 64); err == nil && f > 0 {
		sec := int(math.Ceil(f))
		if sec < 1 {
			sec = 1
		}
		return strconv.Itoa(sec)
	}
	return "2"
}

// SanitizeByeDPIArgsForWindows tokenizes a ByeDPI strategy command line, substitutes {sni} / %s,
// strips Linux-only flags (-S/--md5sig, -Y/--drop-sack, -E/--transparent, -D/--daemon, -F/--tfo, -P/--protect-path),
// removes conflicting listener flags (-i/--ip, -p/--port), normalizes -At,r,s,c -> -At,r,s,
// and converts fractional timeouts (-T1.5) to integer seconds required by ciadpi.exe on Windows.
func SanitizeByeDPIArgsForWindows(rawArgs, sni string) []string {
	sni = normalizeByeDPISNI(sni)
	tokens := splitBatchCommandLine(rawArgs)
	var out []string

	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimSpace(tokens[i])
		if tok == "" {
			continue
		}
		lower := strings.ToLower(tok)
		if lower == "ciadpi.exe" || lower == "ciadpi" || strings.HasSuffix(lower, "\\ciadpi.exe") || strings.HasSuffix(lower, "/ciadpi.exe") {
			continue
		}

		tok = strings.ReplaceAll(tok, "{sni}", sni)
		tok = strings.ReplaceAll(tok, "{SNI}", sni)
		tok = strings.ReplaceAll(tok, "%s", sni)

		// Strip Linux-only no-arg flags
		switch tok {
		case "-S", "--md5sig", "-Y", "--drop-sack", "-E", "--transparent", "-D", "--daemon", "-F", "--tfo":
			continue
		}

		// Strip Linux-only or managed listener flags that take a separate argument
		if tok == "-P" || tok == "--protect-path" || tok == "-w" || tok == "--pidfile" ||
			tok == "-i" || tok == "--ip" || tok == "-p" || tok == "--port" || tok == "-I" || tok == "--conn-ip" {
			if i+1 < len(tokens) {
				i++
			}
			continue
		}
		if strings.HasPrefix(tok, "-P") || strings.HasPrefix(tok, "--protect-path=") ||
			strings.HasPrefix(tok, "-w") || strings.HasPrefix(tok, "--pidfile=") ||
			strings.HasPrefix(tok, "-i") || strings.HasPrefix(tok, "--ip=") ||
			strings.HasPrefix(tok, "-p") || strings.HasPrefix(tok, "--port=") ||
			strings.HasPrefix(tok, "-I") || strings.HasPrefix(tok, "--conn-ip=") {
			continue
		}

		// Sanitize -A / --auto values (strip unsupported 'c' from ByeByeDPI's -At,r,s,c)
		if tok == "-A" || tok == "--auto" {
			if i+1 < len(tokens) {
				i++
				out = append(out, "-A", cleanByeDPIAutoDetectValue(tokens[i]))
			}
			continue
		}
		if strings.HasPrefix(tok, "-A") && len(tok) > 2 {
			out = append(out, "-A"+cleanByeDPIAutoDetectValue(tok[2:]))
			continue
		}
		if strings.HasPrefix(tok, "--auto=") {
			out = append(out, "--auto="+cleanByeDPIAutoDetectValue(tok[len("--auto="):]))
			continue
		}

		// Sanitize -T / --timeout (Windows ciadpi.exe requires integer seconds >= 1)
		if tok == "-T" || tok == "--timeout" {
			if i+1 < len(tokens) {
				i++
				out = append(out, "-T", cleanByeDPITimeoutValue(tokens[i]))
			}
			continue
		}
		if strings.HasPrefix(tok, "-T") && len(tok) > 2 {
			out = append(out, "-T"+cleanByeDPITimeoutValue(tok[2:]))
			continue
		}
		if strings.HasPrefix(tok, "--timeout=") {
			out = append(out, "--timeout="+cleanByeDPITimeoutValue(tok[len("--timeout="):]))
			continue
		}

		out = append(out, tok)
	}
	return out
}

func candidateByeDPIDirs(customDir string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		key := strings.ToLower(filepath.Clean(p))
		if !seen[key] {
			seen[key] = true
			out = append(out, filepath.Clean(p))
		}
	}

	if customDir != "" {
		add(customDir)
		add(filepath.Join(customDir, "byedpi"))
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		add(filepath.Join(exeDir, "byedpi"))
		add(exeDir)
		parent := filepath.Dir(exeDir)
		add(filepath.Join(parent, "byedpi"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".config", "pwdtt", "byedpi"))
	}
	if cwd, err := os.Getwd(); err == nil {
		add(filepath.Join(cwd, "byedpi"))
		add(cwd)
	}
	return out
}

func inspectByeDPISingleDir(dir string) (ciadpiPath string, ok bool) {
	if dir == "" {
		return "", false
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", false
	}
	for _, rel := range []string{
		"ciadpi.exe",
		filepath.Join("bin", "ciadpi.exe"),
		"byedpi.exe",
	} {
		cand := filepath.Join(dir, rel)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand, true
		}
	}
	return "", false
}

// DiscoverByeDPI locates ciadpi.exe, reads installed version, and builds the combined list of strategies.
func DiscoverByeDPI(s AppSettings) ByeDPIInfo {
	customDir := strings.TrimSpace(s.ByeDPIDir)
	strategies := buildByeDPIStrategyList(s.ByeDPICustomStrategies, s.ByeDPISyncedStrategies)
	chosen := pickByeDPIStrategy(strategies, s.ByeDPIStrategy)
	sniPresets := buildByeDPISNIList(s)
	sni := normalizeByeDPISNI(s.ByeDPISNI)
	effectiveTokens := SanitizeByeDPIArgsForWindows(chosen.Args, sni)

	sniSummaries := byedpiTester.getSNISummaries()
	if len(sniSummaries) == 0 && len(s.ByeDPISNITestSummaries) > 0 {
		sniSummaries = cloneSNISummaryMap(s.ByeDPISNITestSummaries)
		recomputeBestSNILocked(sniSummaries)
	}

	info := ByeDPIInfo{
		CustomDir:          customDir,
		Strategies:         strategies,
		Selected:           chosen.ID,
		SelectedName:       chosen.Name,
		SelectedArgs:       chosen.Args,
		EffectiveArgs:      strings.Join(effectiveTokens, " "),
		SNI:                sni,
		SNIPresets:         sniPresets,
		StrategySort:       strings.TrimSpace(s.ByeDPIStrategySort),
		SNISort:            strings.TrimSpace(s.ByeDPISNISort),
		SpeedTestTopN:      normalizeSpeedTestTopN(s.ByeDPISpeedTestTopN),
		SNITestSummaries:   sniSummaries,
		SystemProxy:        resolveByeDPISystemProxySetting(s),
		RecommendedVersion: RecommendedByeDPIVersion,
		ReleasesURL:        ByeDPIReleasesPageURL,
	}

	dirs := candidateByeDPIDirs(customDir)
	for _, d := range dirs {
		if exePath, ok := inspectByeDPISingleDir(d); ok {
			info.ResolvedDir = d
			info.CiadpiPath = exePath
			info.Found = true
			break
		}
	}

	if info.ResolvedDir == "" {
		if customDir != "" {
			info.ResolvedDir = customDir
		} else if exe, err := os.Executable(); err == nil {
			info.ResolvedDir = filepath.Join(filepath.Dir(exe), "byedpi")
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			info.ResolvedDir = filepath.Join(home, ".config", "pwdtt", "byedpi")
		}
	}

	if info.ResolvedDir != "" {
		info.InstalledVersion = readInstalledByeDPIVersion(info.ResolvedDir, info.CiadpiPath)
	}
	return info
}

// byedpiSocksDialer implements tunnelDialer by forwarding TCP connections through
// ciadpi.exe's local SOCKS5 listener (e.g. 127.0.0.1:18089), and sending UDP directly via the physical NIC.
type byedpiSocksDialer struct {
	socksAddr string
}

func (d byedpiSocksDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if strings.HasPrefix(strings.ToLower(network), "udp") {
		return dialDirectPhysical(ctx, network, address)
	}
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return nil, fmt.Errorf("invalid port %q", portStr)
	}

	// Resolve domain name over the physical NIC first so ciadpi.exe connects straight to the real IP
	// without ever touching mihomo's Fake-IP DNS (198.18.0.2:53).
	dialHost := host
	if net.ParseIP(host) == nil {
		if ips, lerr := lookupHostPhysical(ctx, host); lerr == nil && len(ips) > 0 {
			dialHost = ips[0]
		}
	}

	var nd net.Dialer
	c, err := nd.DialContext(ctx, "tcp4", d.socksAddr)
	if err != nil {
		return nil, fmt.Errorf("connect ciadpi socks5 (%s): %w", d.socksAddr, err)
	}

	deadline := time.Now().Add(10 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.SetDeadline(deadline)

	// SOCKS5 greeting: VER=5, NMETHODS=1, NO_AUTH=0
	if _, err := c.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = c.Close()
		return nil, err
	}
	greetResp := make([]byte, 2)
	if _, err := io.ReadFull(c, greetResp); err != nil || greetResp[0] != 0x05 || greetResp[1] != 0x00 {
		_ = c.Close()
		return nil, fmt.Errorf("ciadpi socks5 auth failed")
	}

	// Build SOCKS5 CONNECT request
	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(dialHost); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(dialHost) > 255 {
			_ = c.Close()
			return nil, fmt.Errorf("host too long")
		}
		req = append(req, 0x03, byte(len(dialHost)))
		req = append(req, []byte(dialHost)...)
	}
	var portBytes [2]byte
	binary.BigEndian.PutUint16(portBytes[:], uint16(portNum))
	req = append(req, portBytes[:]...)

	if _, err := c.Write(req); err != nil {
		_ = c.Close()
		return nil, err
	}

	repHdr := make([]byte, 4)
	if _, err := io.ReadFull(c, repHdr); err != nil {
		_ = c.Close()
		return nil, err
	}
	if repHdr[1] != 0x00 {
		_ = c.Close()
		return nil, fmt.Errorf("ciadpi socks5 connect reply=0x%02x", repHdr[1])
	}
	if _, _, err := readSocksAddr(c, repHdr[3]); err != nil {
		_ = c.Close()
		return nil, err
	}

	_ = c.SetDeadline(time.Time{})
	return c, nil
}

func (d byedpiSocksDialer) LookupContextHost(ctx context.Context, host string) ([]string, error) {
	return lookupHostPhysical(ctx, host)
}

type byedpiRunner struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	done     chan struct{}
	port     int
	strategy string
}

var byedpi = &byedpiRunner{}

func waitForLocalTCPPort(addr string, maxWait time.Duration) bool {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp4", addr, 80*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func startByeDPIProcess(ciadpiPath, workDir, rawArgs, sni string, port int) (*exec.Cmd, *bytes.Buffer, []string, error) {
	if !fileExists(ciadpiPath) {
		return nil, nil, nil, fmt.Errorf("не найден ciadpi.exe — нажмите «Установить ByeDPI» во вкладке ByeDPI")
	}

	baseArgs := []string{"-i", "127.0.0.1", "-p", strconv.Itoa(port)}
	if physIP := DetectPhysicalIPv4(); physIP != "" {
		baseArgs = append(baseArgs, "-I", physIP)
	}
	stratArgs := SanitizeByeDPIArgsForWindows(rawArgs, sni)
	fullArgs := append(baseArgs, stratArgs...)

	cmd := exec.Command(ciadpiPath, fullArgs...)
	if workDir != "" {
		cmd.Dir = workDir
	} else {
		cmd.Dir = filepath.Dir(ciadpiPath)
	}
	configureHiddenCmd(cmd)

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	if err := cmd.Start(); err != nil {
		return nil, nil, fullArgs, fmt.Errorf("запуск ciadpi.exe: %w", err)
	}
	return cmd, &outBuf, fullArgs, nil
}

func (b *byedpiRunner) Start(s AppSettings, internalPort int, logf func(level, msg string), onExit func(err error)) (string, error) {
	b.Stop()

	info := DiscoverByeDPI(s)
	if !info.Found || info.CiadpiPath == "" {
		return "", fmt.Errorf("ciadpi.exe не найден в %s — нажмите «Установить ByeDPI» в «Настройках форка → ByeDPI»", info.ResolvedDir)
	}
	if internalPort <= 0 {
		internalPort = DefaultByeDPIInternalPort
	}

	cmd, outBuf, fullArgs, err := startByeDPIProcess(info.CiadpiPath, info.ResolvedDir, info.SelectedArgs, info.SNI, internalPort)
	if err != nil {
		return "", err
	}

	done := make(chan struct{})
	b.mu.Lock()
	b.cmd = cmd
	b.done = done
	b.port = internalPort
	b.strategy = info.Selected
	b.mu.Unlock()

	listenAddr := fmt.Sprintf("127.0.0.1:%d", internalPort)
	go func(c *exec.Cmd, ch chan struct{}, buf *bytes.Buffer) {
		waitErr := c.Wait()
		close(ch)

		b.mu.Lock()
		stillCurrent := b.cmd == c
		if stillCurrent {
			b.cmd = nil
			b.done = nil
		}
		b.mu.Unlock()

		if stillCurrent && onExit != nil {
			if waitErr != nil && buf != nil {
				if outText := strings.TrimSpace(buf.String()); outText != "" {
					waitErr = fmt.Errorf("%w (%s)", waitErr, outText)
				}
			}
			onExit(waitErr)
		}
	}(cmd, done, outBuf)

	_ = waitForLocalTCPPort(listenAddr, 1200*time.Millisecond)
	time.Sleep(40 * time.Millisecond)
	if !b.IsRunning() {
		errText := strings.TrimSpace(outBuf.String())
		if errText == "" {
			errText = "процесс завершился сразу после запуска"
		}
		return "", fmt.Errorf("ciadpi.exe не запустился (%s): %s", strings.Join(fullArgs, " "), errText)
	}

	if logf != nil {
		logf("INFO", fmt.Sprintf("[ByeDPI] Стратегия «%s» запущена (PID %d, SNI=%s, args: %s)",
			info.SelectedName, cmd.Process.Pid, info.SNI, info.EffectiveArgs))
	}
	return listenAddr, nil
}

func (b *byedpiRunner) Stop() bool {
	b.mu.Lock()
	cmd := b.cmd
	done := b.done
	b.cmd = nil
	b.done = nil
	b.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return false
	}
	_ = cmd.Process.Kill()
	if done != nil {
		<-done
	}
	return true
}

func (b *byedpiRunner) IsRunning() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cmd != nil
}
