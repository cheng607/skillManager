package engine

import (
	"fmt"
	"os"
	"path/filepath"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// Adapter administration: list, inspect, save, test and remove tool adapters.
// Built-in adapters ship inside the binary; custom ones live in
// %LOCALAPPDATA%/skillm/adapters and override a built-in with the same id.

// adapterInfo probes one adapter and renders a UI-friendly record.
func adapterInfo(a *adapter.Adapter) map[string]any {
	it := map[string]any{
		"id": a.ID, "name": a.Name, "source": a.Source, "path": a.Path,
		"editable": a.Source == "custom", "dirs": a.Detect.Dirs,
		"marker": a.Detect.Marker, "manifest": a.Skill.Manifest,
		"method": a.Link.Preferred, "version": a.Version,
	}
	if err := a.Probe(); err != nil {
		it["status"] = "notDetected"
		it["error"] = err.Error()
	} else {
		it["status"] = "detected"
		it["skillsDir"] = a.SkillsDir
		it["inUse"] = a.InUse
	}
	it["candidates"] = a.Candidates()
	return it
}

// AdapterList returns every adapter plus the directory custom files live in.
// Hidden built-ins are listed separately so the UI can offer a restore entry.
func (e *Engine) AdapterList() (map[string]any, error) {
	dir, err := adapter.UserDir()
	if err != nil {
		dir = ""
	}
	bindings := map[string]int{}
	if l, lerr := e.Store.LoadLedger(); lerr == nil {
		for _, en := range l.Entries {
			bindings[en.Tool]++
		}
	}
	items := make([]map[string]any, 0)
	for _, id := range adapter.All() {
		a, err := adapter.Load(id)
		if err != nil {
			items = append(items, map[string]any{"id": id, "status": "invalid", "error": err.Error()})
			continue
		}
		it := adapterInfo(a)
		it["bindings"] = bindings[id]
		items = append(items, it)
	}
	hidden := make([]map[string]any, 0)
	for _, id := range adapter.HiddenIDs() {
		it := map[string]any{"id": id, "bindings": bindings[id]}
		if a, berr := adapter.Builtin(id); berr == nil {
			it["name"] = a.Name
			it["dirs"] = a.Detect.Dirs
		}
		hidden = append(hidden, it)
	}
	return map[string]any{"dir": dir, "adapters": items, "hidden": hidden}, nil
}

// AdapterShow returns one adapter's editable fields.
func (e *Engine) AdapterShow(id string) (map[string]any, error) {
	if id == "" {
		return nil, errf(codes.Usage, "tool adapter show <id>")
	}
	a, err := adapter.Load(id)
	if err != nil {
		return nil, err
	}
	return adapterInfo(a), nil
}

// AdapterSave validates a JSON payload, writes it to the user adapter dir and
// immediately re-probes it, so the UI can show detected / notDetected at once.
func (e *Engine) AdapterSave(raw []byte) (map[string]any, error) {
	a, err := adapter.Parse(raw)
	if err != nil {
		return nil, err
	}
	p, ok := adapter.UserPath(a.ID)
	if !ok {
		return nil, errf(codes.State, "cannot resolve adapter directory")
	}
	content, err := jsonBytes(a)
	if err != nil {
		return nil, err
	}
	_, err = e.applyImmediate("adapter.save", "保存工具适配器 "+a.ID, func(backupDir string) ([]model.WriteOp, error) {
		op := model.WriteOp{
			Op: "file.write", Path: p, Content: string(content),
			Note: "写入适配器 " + a.ID,
		}
		if _, statErr := os.Stat(p); statErr == nil {
			op.Backup = &model.BackupInfo{From: p, To: filepath.Join(backupDir, a.ID+".json")}
		} else {
			op.Precheck.NotExists = true
		}
		return []model.WriteOp{op}, nil
	}, nil)
	if err != nil {
		return nil, err
	}
	a.Source, a.Path = "custom", filepath.ToSlash(p)
	info := adapterInfo(a)
	e.log("adapter saved: " + a.ID + " → " + p)
	if info["status"] == "detected" {
		e.log("detected: " + a.ID + " → " + a.SkillsDir)
	}
	return map[string]any{"adapter": info, "file": p, "status": info["status"]}, nil
}

// AdapterRemove retires a tool definition and disconnects it safely:
//   - a custom adapter JSON is deleted (the checkpoint keeps a backup);
//   - a built-in adapter is hidden behind a marker file, because the embedded
//     definition cannot be deleted and should stay restorable;
//   - every projection of that tool is removed in the same transaction, so no
//     junction is left pointing at a tool that no longer appears in the UI.
//
// force is kept for CLI compatibility but is no longer needed: disconnecting
// projections is now part of the transaction instead of a destructive bypass.
func (e *Engine) AdapterRemove(id string, force bool) (map[string]any, error) {
	if id == "" {
		return nil, errf(codes.Usage, "tool adapter remove <id>")
	}
	a, err := adapter.Load(id)
	if err != nil {
		return nil, err
	}
	custom := adapter.HasCustom(id)
	tomb, ok := adapter.TombstonePath(id)
	if !ok {
		return nil, errf(codes.State, "cannot resolve adapter directory")
	}
	projections := 0
	cpID, err := e.applyImmediate("adapter.remove", "移除工具 "+a.Name, func(backupDir string) ([]model.WriteOp, error) {
		ops := make([]model.WriteOp, 0)
		l, lerr := e.Store.LoadLedger()
		if lerr != nil {
			return nil, lerr
		}
		kept := make([]model.Entry, 0, len(l.Entries))
		for _, en := range l.Entries {
			if en.Tool != id {
				kept = append(kept, en)
				continue
			}
			projections++
			// A projection the user already deleted by hand must not block the
			// removal; dropping its ledger entry is still required.
			if !wop.IsJunction(en.Path) {
				continue
			}
			ops = append(ops, model.WriteOp{
				Op: "link.remove", Path: en.Path, Target: en.Target, Kind: "junction",
				Precheck: model.Precheck{IsJunction: true, Target: en.Target},
				Note:     "移除工具时断开投影 " + en.ID,
			})
		}
		if projections > 0 {
			l.Entries = kept
			b, berr := jsonBytes(l)
			if berr != nil {
				return nil, berr
			}
			ops = append(ops, model.WriteOp{
				Op: "file.write", Path: e.Store.LedgerPath, Content: string(b),
				Backup: &model.BackupInfo{From: e.Store.LedgerPath, To: filepath.Join(backupDir, "ledger.json")},
				Note:   "移除 " + id + " 的账本条目",
			})
		}
		if custom {
			p, pok := adapter.UserPath(id)
			if !pok {
				return nil, errf(codes.State, "cannot resolve adapter path")
			}
			ops = append(ops, model.WriteOp{
				Op: "file.remove", Path: p,
				Backup: &model.BackupInfo{From: p, To: filepath.Join(backupDir, id+".json")},
				Note:   "删除自定义适配器 " + id,
			})
			return ops, nil
		}
		marker := fmt.Sprintf("{\n  \"id\": %q,\n  \"hiddenAt\": %q,\n  \"note\": \"built-in adapter hidden; restore with tool adapter restore\"\n}\n", id, util.Now())
		op := model.WriteOp{
			Op: "file.write", Path: tomb, Content: marker,
			Note: "隐藏内置适配器 " + id,
		}
		if _, statErr := os.Stat(tomb); statErr == nil {
			op.Backup = &model.BackupInfo{From: tomb, To: filepath.Join(backupDir, id+".off")}
		} else {
			op.Precheck.NotExists = true
		}
		return append(ops, op), nil
	}, func() error {
		l, lerr := e.Store.LoadLedger()
		if lerr != nil {
			return lerr
		}
		for _, en := range l.Entries {
			if en.Tool == id {
				return errf(codes.VerifyFailed, "ledger entry %s survived adapter removal", en.ID)
			}
		}
		if custom {
			if p, pok := adapter.UserPath(id); pok {
				if _, statErr := os.Stat(p); statErr == nil {
					return errf(codes.VerifyFailed, "adapter file still exists: %s", p)
				}
			}
			return nil
		}
		if !adapter.Hidden(id) {
			return errf(codes.VerifyFailed, "built-in %s is still visible after removal", id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	e.log("adapter removed: " + id)
	kind := "builtin"
	if custom {
		kind = "custom"
	}
	return map[string]any{
		"removed": id, "name": a.Name, "kind": kind,
		"projections": projections, "checkpoint": cpID,
		"restorable": !custom,
	}, nil
}

// AdapterRestore makes a hidden built-in adapter visible again.
func (e *Engine) AdapterRestore(id string) (map[string]any, error) {
	if id == "" {
		return nil, errf(codes.Usage, "tool adapter restore <id>")
	}
	if !adapter.Hidden(id) {
		return nil, errf(codes.NotFound, "%s is not a hidden built-in adapter", id)
	}
	tomb, ok := adapter.TombstonePath(id)
	if !ok {
		return nil, errf(codes.State, "cannot resolve adapter directory")
	}
	cpID, err := e.applyImmediate("adapter.restore", "恢复内置工具 "+id, func(backupDir string) ([]model.WriteOp, error) {
		return []model.WriteOp{{
			Op: "file.remove", Path: tomb,
			Backup: &model.BackupInfo{From: tomb, To: filepath.Join(backupDir, id+".off")},
			Note:   "恢复内置适配器 " + id,
		}}, nil
	}, func() error {
		if adapter.Hidden(id) {
			return errf(codes.VerifyFailed, "%s is still hidden after restore", id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	e.log("adapter restored: " + id)
	return map[string]any{"restored": id, "checkpoint": cpID}, nil
}

// AdapterTest re-probes one adapter and explains every candidate path.
func (e *Engine) AdapterTest(id string) (map[string]any, error) {
	if id == "" {
		return nil, errf(codes.Usage, "tool adapter test <id>")
	}
	a, err := adapter.Load(id)
	if err != nil {
		return nil, err
	}
	return adapterInfo(a), nil
}

// DiscoverTools scans this machine for tools that keep a skills directory and
// returns them already joined with the adapter that covers each one. The join
// lives in the adapter package (see adapter.Index), so "same directory" means
// the same thing here and in detection.
func (e *Engine) DiscoverTools() (map[string]any, error) {
	ix := adapter.BuildIndex()
	tools := adapter.DiscoverAll(ix)
	return map[string]any{"tools": tools, "catalog": adapter.CatalogForUI()}, nil
}
