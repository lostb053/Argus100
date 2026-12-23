package collect

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func sample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The samples are real smartctl 7.5 answers, without serial numbers.
func TestParseSmartSamples(t *testing.T) {
	ssd := parseSmart("sda", sample(t, "smart_ata.json"))
	if ssd.Passed == nil || !*ssd.Passed || ssd.Type != "SSD" || ssd.TempC != 27 || ssd.PowerOnHours != 741 || ssd.WearPercent != nil || ssd.Error != "" {
		t.Errorf("ssd = %+v", ssd)
	}
	nvme := parseSmart("sdb", sample(t, "smart_nvme.json"))
	if nvme.Passed == nil || !*nvme.Passed || nvme.Type != "NVMe" || nvme.WearPercent == nil || *nvme.WearPercent != 23 || nvme.Size != 512110190592 {
		t.Errorf("nvme = %+v", nvme)
	}
	usb := parseSmart("sdd", sample(t, "smart_sat.json"))
	if usb.Passed != nil || usb.Error != "needs administrator rights to read" {
		t.Errorf("usb = %+v", usb)
	}
}

func TestParseSmartTrouble(t *testing.T) {
	hdd := parseSmart("sda", []byte(`{"device":{"protocol":"ATA"},"model_name":"X","rotation_rate":7200,"smart_status":{"passed":false},
		"ata_smart_attributes":{"table":[{"id":5,"value":90,"raw":{"value":12}},{"id":197,"value":100,"raw":{"value":3}},
		{"id":198,"value":100,"raw":{"value":2}},{"id":231,"value":85,"raw":{"value":0}}]}}`))
	if hdd.Type != "HDD" || *hdd.Passed || hdd.Reallocated != 12 || hdd.Pending != 3 || hdd.Uncorrectable != 2 || *hdd.WearPercent != 15 {
		t.Errorf("hdd = %+v", hdd)
	}
	warn := parseSmart("n", []byte(`{"device":{"protocol":"NVMe"},"smart_status":{"passed":true},"nvme_smart_health_information_log":{"critical_warning":4}}`))
	if *warn.Passed {
		t.Error("a critical warning counted as passed")
	}
	asleep := parseSmart("sdb", []byte(`{"smartctl":{"messages":[{"string":"Device is in STANDBY mode, exit(2)"}]}}`))
	if !asleep.Asleep || asleep.Error != "" {
		t.Errorf("asleep = %+v", asleep)
	}
}

func TestDriveID(t *testing.T) {
	id := func(model, serial string) string {
		return parseSmart("sda", []byte(`{"model_name":"`+model+`","serial_number":"`+serial+`"}`)).ID
	}
	a := id("X", "S3R1AL")
	if len(a) != 16 || strings.Contains(a, "S3R1AL") || a != id("X", "S3R1AL") || a == id("X", "S3R1AM") || a == id("Y", "S3R1AL") {
		t.Errorf("id = %q", a)
	}
	if id("X", "") != "" { // some USB cases hide it
		t.Error("drives without a serial number would share one")
	}
}

func TestParseSmartOutput(t *testing.T) {
	drives, err := parseSmartOutput("@@smart sda\nsudo: a password is required\n@@smart nvme0n1\n" + string(sample(t, "smart_nvme.json")) + "\n@@end\n")
	if err != nil || len(drives) != 2 {
		t.Fatalf("drives = %+v, err %v", drives, err)
	}
	if drives[0].Device != "sda" || drives[0].Error == "" || drives[1].Device != "nvme0n1" || drives[1].Passed == nil {
		t.Errorf("drives = %+v", drives)
	}
	if _, err := parseSmartOutput("@@missing\n@@end\n"); !errors.Is(err, ErrNoSmartctl) {
		t.Errorf("err = %v", err)
	}
	if _, err := parseSmartOutput("@@smart sda\n{"); !errors.Is(err, ErrTruncated) {
		t.Errorf("err = %v", err)
	}
}
