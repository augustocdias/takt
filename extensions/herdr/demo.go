package panel

import (
	"fmt"
	"time"

	"takt.now/takt/internal/model"
)

// Demo never reads sign-ins, sessions or a coordinator and offers no actions.
func sampleAccountData(now time.Time) []byte {
	t := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	return []byte(fmt.Sprintf(`{"providers":[
      {"id":"claude","name":"Claude Code","active":"work","accounts":[
        {"id":"work","name":"Work","plan":"Ultra","windows":[{"name":"Session","used":68,"reset":"%s"},{"name":"Fable Weekly","used":72},{"name":"Weekly","used":42,"reset":"%s"}]},
        {"id":"home","name":"Personal","plan":"Pro","windows":[{"name":"Session","used":14,"reset":"%s"},{"name":"Weekly","used":23,"reset":"%s"}]}]},
      {"id":"codex","name":"Codex","active":"studio","accounts":[
        {"id":"studio","name":"Studio","plan":"Business","credits":124.5,"windows":[{"name":"Session","used":92,"reset":"%s"},{"name":"Weekly","used":52,"reset":"%s"}]}]},
      {"id":"agy","name":"Antigravity","active":"home","accounts":[
        {"id":"home","name":"Personal","plan":"Pro","windows":[{"name":"Gemini","used":32,"reset":"%s"},{"name":"Claude","used":17,"reset":"%s"}]}]}
    ]}`, t(134*time.Minute), t(75*time.Hour), t(222*time.Minute), t(132*time.Hour), t(23*time.Minute), t(40*time.Hour), t(186*time.Minute), t(76*time.Minute)))
}

func sampleFleet(now time.Time) snapshot {
	var history []model.TelemetryPoint
	for i, v := range []float64{14, 23, 42, 38, 51, 48, 69, 35, 12, 16, 30, 41, 20, 19, 45, 68, 74, 54, 49, 60} {
		history = append(history, model.TelemetryPoint{CPUUser: v, CPUSys: v / 5, MemUsedPct: 44 + float64(i), GPUUtil: float64(i*17%51) + 16, DiskReadBPS: int64(v * 10000), DiskWriteBPS: int64(i%4) * 42000, NetRxBPS: int64(i%7) * 2400, NetTxBPS: int64(i%3) * 1300})
	}
	return fleet(model.StatusSummary{
		MedianSubmitSec: 5, P90SubmitSec: 32, Machines: []model.MachineStatus{
			{Machine: model.Machine{Name: "atlas", History: history, GPUMemMeasured: true, GPUs: []model.GPU{{Vendor: "nvidia", Model: "RTX 4090", MemMB: 24576, MemUsedMB: 12288, UtilKnown: true, UtilPct: 16}}, FreeDiskGB: 608, Telemetry: &model.MachineTelemetry{DiskIOKnown: true, DiskReadBPS: 600000, DiskWriteBPS: 126000, NetKnown: true, NetRxBPS: 12000}, Load1: 5.1, Online: true, OS: "linux", Arch: "amd64", Cores: 24, CPUUsePct: 72, MemTotalMB: 65536, MemAvailMB: 24064}, VRAM: []model.VRAMBar{{Name: "RTX 4090", TotalMB: 24576, UsedMB: 12288, HeldMB: 1024}}, RunningJobs: 1},
			{Machine: model.Machine{Name: "mini", AutoSleep: true, Load1: 2.4, Online: true, OS: "darwin", Arch: "arm64", Cores: 10, CPUUsePct: 41, MemTotalMB: 16384, MemAvailMB: 9152}, RunningJobs: 1},
			{Machine: model.Machine{Name: "notebook", OS: "windows", Arch: "amd64", State: "asleep"}},
		},
		Recent: []model.Job{{ID: "build-17", Kind: "Package app", Project: "studio", Machine: "mini", State: model.StateFailed, ExitCode: 1, StartedAt: now.Add(-15 * time.Minute), EndedAt: now.Add(-12 * time.Minute)}},
		Running: []model.Job{
			{ID: "test-18", Kind: "Unit tests", Priority: model.PriorityShip, Needs: model.Needs{Cores: 8, MemMB: 12288}, Project: "journal", Machine: "atlas", State: model.StateRunning, StartedAt: now.Add(-4 * time.Minute)},
			{ID: "build-19", Kind: "Xcode build", Priority: model.PriorityCheck, Needs: model.Needs{Cores: 6, MemMB: 4096}, Project: "studio", Machine: "mini", State: model.StateRunning, StartedAt: now.Add(-2 * time.Minute)},
		},
		Queued: []model.Job{{ID: "test-20", Kind: "Integration tests", Priority: model.PriorityExplore, CreatedAt: now.Add(-3 * time.Minute), Needs: model.Needs{Cores: 8, MemMB: 16384}, Project: "engine", State: model.StateQueued, WaitShort: "Waits for GPU memory", WaitReason: "Needs 14G of GPU memory. 11G available on atlas."}},
	}, now)
}
