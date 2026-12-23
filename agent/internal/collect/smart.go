package collect

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Drive is the SMART health of one physical drive.
type Drive struct {
	Device string `json:"device"` // e.g. "sda" or "nvme0n1"
	// ID stays the same when the device name does not. It is made from the
	// serial number, without giving it away.
	ID    string `json:"id,omitempty"`
	Model string `json:"model,omitempty"`
	Type  string `json:"type,omitempty"` // "NVMe", "SSD" or "HDD"
	Size  uint64 `json:"size,omitempty"` // in bytes
	// Passed is the drive's own verdict. Missing when it could not be read.
	Passed       *bool `json:"passed,omitempty"`
	TempC        int   `json:"tempC,omitempty"`
	PowerOnHours int64 `json:"powerOnHours,omitempty"`
	// WearPercent is how much of the rated write endurance is used up. Drives
	// may go beyond 100. Missing when the drive does not report it.
	WearPercent *int `json:"wearPercent,omitempty"`
	// Reallocated counts bad sectors already replaced with spares.
	Reallocated int64 `json:"reallocated,omitempty"`
	// NewlyBad is how many of them were added lately; see package trend.
	NewlyBad int64 `json:"newlyBad,omitempty"`
	// Pending counts unreadable sectors waiting to be replaced.
	Pending int64 `json:"pending,omitempty"`
	// Uncorrectable counts data errors the drive could not repair.
	Uncorrectable int64 `json:"uncorrectable,omitempty"`
	// Asleep means the drive was spun down and was not woken to be read.
	Asleep bool   `json:"asleep,omitempty"`
	Error  string `json:"error,omitempty"`
}

// DriveReader is implemented by collectors that can read SMART data.
type DriveReader interface {
	ReadDrives(ctx context.Context) ([]Drive, error)
}

// ErrNoSmartctl means smartmontools is not installed on the host.
var ErrNoSmartctl = errors.New("smartctl is not installed (package smartmontools)")

// errNeedsAdmin is shown for a drive this user may not open.
const errNeedsAdmin = "needs administrator rights to read"

// smartArgs are the only options smartctl is ever run with. The sudoers rule in
// the README allows exactly these. "-n standby" leaves sleeping drives asleep.
const smartArgs = "-n standby -j -i -H -A"

// linuxSmartScript reads every SATA and NVMe drive. It works locally and over
// SSH, as root or through a narrow sudoers rule.
const linuxSmartScript = `export LC_ALL=C
S=/usr/sbin/smartctl
if [ -x "$S" ]; then
  [ "$(id -u)" = 0 ] && R= || R='sudo -n'
  for d in $(lsblk -dno NAME,TYPE | awk '$2 == "disk" && $1 ~ /^(sd[a-z]+|nvme[0-9]+n[0-9]+)$/ {print $1}'); do
    echo "@@smart $d"; $R "$S" ` + smartArgs + ` "/dev/$d" 2>&1
  done
else
  echo '@@missing'
fi
echo '@@end'
`

// parseSmartOutput reads the output of linuxSmartScript.
func parseSmartOutput(out string) ([]Drive, error) {
	sec, order, err := splitSectionsOrdered(out)
	if err != nil {
		return nil, err
	}
	if _, ok := sec["missing"]; ok {
		return nil, ErrNoSmartctl
	}
	var drives []Drive
	for _, name := range order {
		if dev, ok := strings.CutPrefix(name, "smart "); ok {
			drives = append(drives, parseSmart(dev, []byte(sec[name])))
		}
	}
	return drives, nil
}

// smartJSON is the part of smartctl's JSON output that is used.
type smartJSON struct {
	Smartctl struct {
		Messages []struct {
			String string `json:"string"`
		} `json:"messages"`
	} `json:"smartctl"`
	Device struct {
		Protocol string `json:"protocol"`
	} `json:"device"`
	ModelName    string `json:"model_name"`
	SerialNumber string `json:"serial_number"`
	RotationRate int    `json:"rotation_rate"`
	UserCapacity struct {
		Bytes uint64 `json:"bytes"`
	} `json:"user_capacity"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature struct {
		Current int `json:"current"`
	} `json:"temperature"`
	PowerOnTime struct {
		Hours int64 `json:"hours"`
	} `json:"power_on_time"`
	EnduranceUsed *struct {
		CurrentPercent int `json:"current_percent"`
	} `json:"endurance_used"`
	NVMe *struct {
		CriticalWarning int   `json:"critical_warning"`
		PercentageUsed  int   `json:"percentage_used"`
		MediaErrors     int64 `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
	ATA struct {
		Table []struct {
			ID    int `json:"id"`
			Value int `json:"value"`
			Raw   struct {
				Value int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
}

// ATA attribute numbers.
const (
	ataReallocated   = 5
	ataWearLeveling  = 177 // the normalised value counts down from 100
	ataReportedUncor = 187
	ataPending       = 197
	ataOfflineUncor  = 198
	ataLifeLeft      = 231 // likewise
)

// parseSmart reads one drive's smartctl JSON. smartctl's exit status is not
// needed: whatever it stands for is in the JSON too.
func parseSmart(device string, raw []byte) Drive {
	d := Drive{Device: device}
	var j smartJSON
	if err := json.Unmarshal(raw, &j); err != nil {
		text := strings.TrimSpace(string(raw))
		if strings.Contains(text, "sudo:") {
			d.Error = "not permitted: add the smartctl sudoers rule from the README"
		} else {
			d.Error = fmt.Sprintf("unreadable smartctl answer: %.120s", text)
		}
		return d
	}
	d.Model = j.ModelName
	d.ID = driveID(j.ModelName, j.SerialNumber)
	d.Size = j.UserCapacity.Bytes
	switch {
	case j.Device.Protocol == "NVMe":
		d.Type = "NVMe"
	case j.RotationRate > 0:
		d.Type = "HDD"
	case j.ModelName != "":
		d.Type = "SSD"
	}
	if j.SmartStatus == nil {
		d.setUnread(j)
		return d
	}
	passed := j.SmartStatus.Passed
	d.TempC = j.Temperature.Current
	d.PowerOnHours = j.PowerOnTime.Hours
	if n := j.NVMe; n != nil {
		passed = passed && n.CriticalWarning == 0
		d.WearPercent = &n.PercentageUsed
		d.Uncorrectable = n.MediaErrors
	}
	d.Passed = &passed
	d.readATA(j)
	if j.EnduranceUsed != nil {
		d.WearPercent = &j.EnduranceUsed.CurrentPercent
	}
	return d
}

func driveID(model, serial string) string {
	if serial == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(model + "\x00" + serial))
	return hex.EncodeToString(sum[:8])
}

// setUnread says why there is no verdict.
func (d *Drive) setUnread(j smartJSON) {
	d.Error = "no SMART data"
	for _, m := range j.Smartctl.Messages {
		switch {
		case strings.Contains(m.String, "STANDBY") || strings.Contains(m.String, "SLEEP"):
			d.Asleep, d.Error = true, ""
			return
		case strings.Contains(m.String, "Error=5"), strings.Contains(m.String, "Permission denied"):
			d.Error = errNeedsAdmin
			return
		}
		d.Error = m.String
	}
}

func (d *Drive) readATA(j smartJSON) {
	for _, a := range j.ATA.Table {
		switch a.ID {
		case ataReallocated:
			d.Reallocated = a.Raw.Value
		case ataPending:
			d.Pending = a.Raw.Value
		case ataReportedUncor, ataOfflineUncor:
			d.Uncorrectable = max(d.Uncorrectable, a.Raw.Value)
		case ataWearLeveling, ataLifeLeft:
			if a.Value > 0 && a.Value <= 100 {
				used := 100 - a.Value
				d.WearPercent = &used
			}
		}
	}
}
