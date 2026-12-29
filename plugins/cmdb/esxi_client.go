package cmdb

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lazyautoops/lazy-auto-ops/internal/core"
	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/view"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func connectESXiClient(ctx context.Context, host ESXiHost, plainPwd string) (*govmomi.Client, error) {
	addr := strings.TrimSpace(host.Host)
	if addr == "" {
		return nil, fmt.Errorf("ESXi 主机地址不能为空")
	}
	port := host.Port
	if port <= 0 {
		port = 443
	}
	rawURL := fmt.Sprintf("https://%s:%d/sdk", addr, port)
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("无效的 ESXi 地址: %w", err)
	}
	user := strings.TrimSpace(host.Username)
	if user == "" {
		user = "root"
	}
	u.User = url.UserPassword(user, plainPwd)

	client, err := govmomi.NewClient(ctx, u, host.Insecure)
	if err != nil {
		return nil, fmt.Errorf("连接 ESXi(%s:%d) 失败: %w", addr, port, err)
	}
	return client, nil
}

func isESXiLicenseRestrictedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "restrictedversion") ||
		strings.Contains(msg, "current license") ||
		strings.Contains(msg, "prohibits execution") ||
		strings.Contains(msg, "esxi version prohibits")
}

func execESXiSSH(host ESXiHost, plainPwd, command string) (string, error) {
	port := host.SSHPort
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(host.Username)
	if user == "" {
		user = "root"
	}
	client := &core.SSHClient{
		Host:     strings.TrimSpace(host.Host),
		Port:     port,
		Username: user,
		Password: plainPwd,
		Timeout:  20 * time.Second,
	}
	stdout, stderr, err := client.Execute(command)
	if err != nil {
		errDetail := strings.TrimSpace(stderr)
		if errDetail == "" {
			errDetail = err.Error()
		}
		return stdout, fmt.Errorf("ESXi SSH 执行失败（请确认已在 ESXi 开启 SSH 服务）: %s", errDetail)
	}
	return stdout, nil
}

func countSnapshotTree(trees []types.VirtualMachineSnapshotTree) int {
	total := 0
	for _, t := range trees {
		total++
		if len(t.ChildSnapshotList) > 0 {
			total += countSnapshotTree(t.ChildSnapshotList)
		}
	}
	return total
}

func flattenSnapshotTree(trees []types.VirtualMachineSnapshotTree, currentRef string, depth int, out *[]ESXiSnapshotItem) {
	for _, t := range trees {
		*out = append(*out, ESXiSnapshotItem{
			ID:          t.Id,
			MoRef:       t.Snapshot.Value,
			Name:        t.Name,
			Description: t.Description,
			CreateTime:  t.CreateTime.Local().Format("2006-01-02 15:04:05"),
			State:       string(t.State),
			IsCurrent:   currentRef != "" && t.Snapshot.Value == currentRef,
			Depth:       depth,
		})
		if len(t.ChildSnapshotList) > 0 {
			flattenSnapshotTree(t.ChildSnapshotList, currentRef, depth+1, out)
		}
	}
}

type esxiInventoryResult struct {
	HostSnapshot ESXiHost
	VMs          []ESXiVMItem
	Datastores   []ESXiDatastoreItem
	Networks     []ESXiNetworkItem
}

func collectESXiInventory(host ESXiHost, plainPwd string) (*esxiInventoryResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return nil, err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	m := view.NewManager(client.Client)
	res := &esxiInventoryResult{HostSnapshot: host}
	now := time.Now()
	res.HostSnapshot.LastSyncAt = &now
	res.HostSnapshot.Status = 1
	res.HostSnapshot.StatusReason = ""

	// 1. 采集宿主机硬件与实时资源水位
	hv, err := m.CreateContainerView(ctx, client.ServiceContent.RootFolder, []string{"HostSystem"}, true)
	if err == nil {
		var hss []mo.HostSystem
		if rErr := hv.Retrieve(ctx, []string{"HostSystem"}, []string{"summary", "hardware.systemInfo"}, &hss); rErr == nil && len(hss) > 0 {
			var totalCores, totalThreads int
			var totalCPUMHz, usedCPUMHz, totalMemMB, usedMemMB, maxUptime int64
			for i, hs := range hss {
				hw := hs.Summary.Hardware
				qs := hs.Summary.QuickStats
				cfg := hs.Summary.Config
				if i == 0 {
					if cfg.Product != nil {
						res.HostSnapshot.Version = firstNonEmpty(cfg.Product.FullName, cfg.Product.Version)
						res.HostSnapshot.Build = cfg.Product.Build
					}
					res.HostSnapshot.Vendor = strings.TrimSpace(hw.Vendor)
					res.HostSnapshot.Model = strings.TrimSpace(hw.Model)
					res.HostSnapshot.CPUModel = strings.TrimSpace(hw.CpuModel)
				}
				totalCores += int(hw.NumCpuCores)
				totalThreads += int(hw.NumCpuThreads)
				totalCPUMHz += int64(hw.CpuMhz) * int64(hw.NumCpuCores)
				usedCPUMHz += int64(qs.OverallCpuUsage)
				totalMemMB += hw.MemorySize / (1024 * 1024)
				usedMemMB += int64(qs.OverallMemoryUsage)
				if int64(qs.Uptime) > maxUptime {
					maxUptime = int64(qs.Uptime)
				}
			}
			res.HostSnapshot.CPUCores = totalCores
			res.HostSnapshot.CPUThreads = totalThreads
			res.HostSnapshot.CPUMHz = totalCPUMHz
			res.HostSnapshot.CPUUsageMHz = usedCPUMHz
			res.HostSnapshot.MemTotalMB = totalMemMB
			res.HostSnapshot.MemUsedMB = usedMemMB
			res.HostSnapshot.UptimeSec = maxUptime
		}
		_ = hv.Destroy(ctx)
	}

	// 2. 采集数据存储池 (Datastore)
	dsv, err := m.CreateContainerView(ctx, client.ServiceContent.RootFolder, []string{"Datastore"}, true)
	if err == nil {
		var dss []mo.Datastore
		if rErr := dsv.Retrieve(ctx, []string{"Datastore"}, []string{"summary"}, &dss); rErr == nil {
			const gb = 1024.0 * 1024.0 * 1024.0
			var totalStorageGB, usedStorageGB float64
			for _, ds := range dss {
				capGB := float64(ds.Summary.Capacity) / gb
				freeGB := float64(ds.Summary.FreeSpace) / gb
				usedGB := capGB - freeGB
				if usedGB < 0 {
					usedGB = 0
				}
				pct := 0.0
				if capGB > 0 {
					pct = (usedGB / capGB) * 100
				}
				totalStorageGB += capGB
				usedStorageGB += usedGB
				res.Datastores = append(res.Datastores, ESXiDatastoreItem{
					HostID:     host.ID,
					HostName:   firstNonEmpty(host.Name, host.Host),
					Name:       ds.Summary.Name,
					Type:       ds.Summary.Type,
					Accessible: ds.Summary.Accessible,
					CapacityGB: round2(capGB),
					FreeGB:     round2(freeGB),
					UsedGB:     round2(usedGB),
					UsePercent: round1(pct),
					URL:        ds.Summary.Url,
				})
			}
			res.HostSnapshot.StorageTotalGB = round2(totalStorageGB)
			res.HostSnapshot.StorageUsedGB = round2(usedStorageGB)
		}
		_ = dsv.Destroy(ctx)
	}

	// 3. 采集虚拟网络 / 端口组
	nv, err := m.CreateContainerView(ctx, client.ServiceContent.RootFolder, []string{"Network"}, true)
	if err == nil {
		var nets []mo.Network
		if rErr := nv.Retrieve(ctx, []string{"Network"}, []string{"name", "vm"}, &nets); rErr == nil {
			for _, n := range nets {
				res.Networks = append(res.Networks, ESXiNetworkItem{
					HostID:   host.ID,
					HostName: firstNonEmpty(host.Name, host.Host),
					Name:     n.Name,
					MoRef:    n.Self.Value,
					VMCount:  len(n.Vm),
				})
			}
		}
		_ = nv.Destroy(ctx)
	}

	// 4. 采集虚拟机清单
	vmv, err := m.CreateContainerView(ctx, client.ServiceContent.RootFolder, []string{"VirtualMachine"}, true)
	if err == nil {
		var vms []mo.VirtualMachine
		if rErr := vmv.Retrieve(ctx, []string{"VirtualMachine"}, []string{"summary", "guest", "snapshot", "config"}, &vms); rErr == nil {
			const gb = 1024.0 * 1024.0 * 1024.0
			runningCnt := 0
			for _, vm := range vms {
				power := string(vm.Summary.Runtime.PowerState)
				if power == "poweredOn" {
					runningCnt++
				}
				ip := strings.TrimSpace(vm.Summary.Guest.IpAddress)
				if ip == "" && vm.Guest != nil {
					ip = strings.TrimSpace(vm.Guest.IpAddress)
				}
				guestOS := strings.TrimSpace(vm.Summary.Config.GuestFullName)
				if guestOS == "" && vm.Guest != nil {
					guestOS = strings.TrimSpace(vm.Guest.GuestFullName)
				}
				snapCnt := 0
				if vm.Snapshot != nil {
					snapCnt = countSnapshotTree(vm.Snapshot.RootSnapshotList)
				}
				var usedGB, provGB float64
				if vm.Summary.Storage != nil {
					usedGB = float64(vm.Summary.Storage.Committed) / gb
					provGB = float64(vm.Summary.Storage.Committed+vm.Summary.Storage.Uncommitted) / gb
				}
				res.VMs = append(res.VMs, ESXiVMItem{
					HostID:        host.ID,
					HostName:      firstNonEmpty(host.Name, host.Host),
					HostAddr:      host.Host,
					MoRef:         vm.Self.Value,
					Name:          vm.Summary.Config.Name,
					PowerState:    power,
					GuestOS:       guestOS,
					GuestState:    vm.Summary.Guest.GuestId,
					ToolsStatus:   string(vm.Summary.Guest.ToolsRunningStatus),
					IPAddress:     ip,
					NumCPU:        vm.Summary.Config.NumCpu,
					MemoryMB:      vm.Summary.Config.MemorySizeMB,
					CPUUsageMHz:   vm.Summary.QuickStats.OverallCpuUsage,
					MemUsageMB:    vm.Summary.QuickStats.GuestMemoryUsage,
					StorageUsedGB: round2(usedGB),
					StorageProvGB: round2(provGB),
					UptimeSec:     vm.Summary.QuickStats.UptimeSeconds,
					SnapshotCount: snapCnt,
					Annotation:    vm.Summary.Config.Annotation,
					IsTemplate:    vm.Summary.Config.Template,
				})
			}
			res.HostSnapshot.VMCount = len(res.VMs)
			res.HostSnapshot.RunningVMCount = runningCnt
		}
		_ = vmv.Destroy(ctx)
	}

	sort.Slice(res.VMs, func(i, j int) bool {
		if res.VMs[i].PowerState != res.VMs[j].PowerState {
			return res.VMs[i].PowerState == "poweredOn"
		}
		return strings.ToLower(res.VMs[i].Name) < strings.ToLower(res.VMs[j].Name)
	})

	return res, nil
}

func vmObjectByMoRef(client *govmomi.Client, vmRef string) *object.VirtualMachine {
	ref := types.ManagedObjectReference{
		Type:  "VirtualMachine",
		Value: strings.TrimSpace(vmRef),
	}
	return object.NewVirtualMachine(client.Client, ref)
}

func powerControlESXiVM(host ESXiHost, plainPwd, vmRef, action string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return "", err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	action = strings.ToLower(strings.TrimSpace(action))

	var apiErr error
	var label string
	switch action {
	case "on", "start":
		label = "开机"
		var task *object.Task
		task, apiErr = vm.PowerOn(ctx)
		if apiErr == nil {
			apiErr = task.Wait(ctx)
		}
	case "off", "stop":
		label = "强制断电"
		var task *object.Task
		task, apiErr = vm.PowerOff(ctx)
		if apiErr == nil {
			apiErr = task.Wait(ctx)
		}
	case "shutdown":
		label = "优雅关机"
		apiErr = vm.ShutdownGuest(ctx)
	case "reboot":
		label = "优雅重启"
		apiErr = vm.RebootGuest(ctx)
	case "reset":
		label = "强制重启"
		var task *object.Task
		task, apiErr = vm.Reset(ctx)
		if apiErr == nil {
			apiErr = task.Wait(ctx)
		}
	case "suspend":
		label = "挂起"
		var task *object.Task
		task, apiErr = vm.Suspend(ctx)
		if apiErr == nil {
			apiErr = task.Wait(ctx)
		}
	default:
		return "", fmt.Errorf("不支持的电源操作: %s", action)
	}

	if apiErr == nil {
		return fmt.Sprintf("虚拟机已执行%s（vSphere API）", label), nil
	}

	// 免费版 ESXi 许可证写限制时，自动尝试 SSH vim-cmd 兜底
	if isESXiLicenseRestrictedErr(apiErr) {
		if _, numErr := strconv.Atoi(vmRef); numErr == nil {
			vimMap := map[string]string{
				"on":       "on",
				"start":    "on",
				"off":      "off",
				"stop":     "off",
				"shutdown": "shutdown",
				"reboot":   "reboot",
				"reset":    "reset",
				"suspend":  "suspend",
			}
			if subCmd, ok := vimMap[action]; ok {
				if _, sshErr := execESXiSSH(host, plainPwd, fmt.Sprintf("vim-cmd vmsvc/power.%s %s", subCmd, vmRef)); sshErr == nil {
					return fmt.Sprintf("虚拟机已执行%s（免费版 ESXi 自动切换 SSH vim-cmd 成功）", label), nil
				} else {
					return "", fmt.Errorf("免费版 ESXi 禁止 API 写操作，尝试 SSH 兜底失败: %v", sshErr)
				}
			}
		}
	}

	return "", fmt.Errorf("%s失败: %w", label, apiErr)
}

func reconfigureESXiVM(host ESXiHost, plainPwd, vmRef string, numCPUs int32, memoryMB int64, annotation string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	spec := types.VirtualMachineConfigSpec{}
	if numCPUs > 0 {
		spec.NumCPUs = numCPUs
	}
	if memoryMB > 0 {
		spec.MemoryMB = memoryMB
	}
	spec.Annotation = annotation

	task, err := vm.Reconfigure(ctx, spec)
	if err != nil {
		if isESXiLicenseRestrictedErr(err) {
			return fmt.Errorf("当前 ESXi 为免费版许可证，禁止通过 API 修改虚拟机配置")
		}
		return err
	}
	return task.Wait(ctx)
}

func listESXiVMSnapshots(host ESXiHost, plainPwd, vmRef string) ([]ESXiSnapshotItem, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return nil, err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	var mvm mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"snapshot"}, &mvm); err != nil {
		return nil, err
	}
	var out []ESXiSnapshotItem
	if mvm.Snapshot != nil {
		curRef := ""
		if mvm.Snapshot.CurrentSnapshot != nil {
			curRef = mvm.Snapshot.CurrentSnapshot.Value
		}
		flattenSnapshotTree(mvm.Snapshot.RootSnapshotList, curRef, 0, &out)
	}
	return out, nil
}

func createESXiVMSnapshot(host ESXiHost, plainPwd, vmRef, name, desc string, memory, quiesce bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return "", err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	task, err := vm.CreateSnapshot(ctx, name, desc, memory, quiesce)
	if err == nil {
		err = task.Wait(ctx)
	}
	if err == nil {
		return "快照创建成功（vSphere API）", nil
	}

	if isESXiLicenseRestrictedErr(err) {
		if _, numErr := strconv.Atoi(vmRef); numErr == nil {
			memFlag, qFlag := 0, 0
			if memory {
				memFlag = 1
			}
			if quiesce {
				qFlag = 1
			}
			cmd := fmt.Sprintf("vim-cmd vmsvc/snapshot.create %s '%s' '%s' %d %d",
				vmRef, escapeLogSingleQuote(name), escapeLogSingleQuote(desc), memFlag, qFlag)
			if _, sshErr := execESXiSSH(host, plainPwd, cmd); sshErr == nil {
				return "快照创建成功（免费版 ESXi SSH vim-cmd 兜底）", nil
			} else {
				return "", fmt.Errorf("免费版 ESXi 禁止 API 创建快照，SSH 兜底失败: %v", sshErr)
			}
		}
	}
	return "", fmt.Errorf("创建快照失败: %w", err)
}

func revertESXiVMSnapshot(host ESXiHost, plainPwd, vmRef, snapRef string, snapID int32) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return "", err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	task, err := vm.RevertToSnapshot(ctx, snapRef, false)
	if err == nil {
		err = task.Wait(ctx)
	}
	if err == nil {
		return "已成功恢复至所选快照", nil
	}

	if isESXiLicenseRestrictedErr(err) && snapID > 0 {
		if _, numErr := strconv.Atoi(vmRef); numErr == nil {
			cmd := fmt.Sprintf("vim-cmd vmsvc/snapshot.revert %s %d 0", vmRef, snapID)
			if _, sshErr := execESXiSSH(host, plainPwd, cmd); sshErr == nil {
				return "已恢复至所选快照（免费版 ESXi SSH vim-cmd 兜底）", nil
			}
		}
	}
	return "", fmt.Errorf("恢复快照失败: %w", err)
}

func removeESXiVMSnapshot(host ESXiHost, plainPwd, vmRef, snapRef string, snapID int32, removeChildren bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return "", err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	task, err := vm.RemoveSnapshot(ctx, snapRef, removeChildren, nil)
	if err == nil {
		err = task.Wait(ctx)
	}
	if err == nil {
		return "快照已删除", nil
	}

	if isESXiLicenseRestrictedErr(err) && snapID > 0 {
		if _, numErr := strconv.Atoi(vmRef); numErr == nil {
			rc := 0
			if removeChildren {
				rc = 1
			}
			cmd := fmt.Sprintf("vim-cmd vmsvc/snapshot.remove %s %d %d", vmRef, snapID, rc)
			if _, sshErr := execESXiSSH(host, plainPwd, cmd); sshErr == nil {
				return "快照已删除（免费版 ESXi SSH vim-cmd 兜底）", nil
			}
		}
	}
	return "", fmt.Errorf("删除快照失败: %w", err)
}

func acquireESXiConsoleInfo(host ESXiHost, plainPwd, vmRef string) (map[string]interface{}, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return nil, err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	port := host.Port
	if port <= 0 {
		port = 443
	}
	esxiWebURL := fmt.Sprintf("https://%s:%d/ui/#/host/vms/%s", host.Host, port, vmRef)

	ticket, err := vm.AcquireTicket(ctx, "webmks")
	if err != nil {
		return map[string]interface{}{
			"ticket_supported": false,
			"esxi_web_url":     esxiWebURL,
			"hint":             "获取 WebMKS 票据受限（" + err.Error() + "），可直接打开 ESXi 原生 Web 控制台",
		}, nil
	}
	wsHost := firstNonEmpty(ticket.Host, host.Host)
	wsPort := ticket.Port
	if wsPort <= 0 {
		wsPort = int32(port)
	}
	wssURL := fmt.Sprintf("wss://%s:%d/ticket/%s", wsHost, wsPort, ticket.Ticket)

	return map[string]interface{}{
		"ticket_supported": true,
		"ticket":           ticket.Ticket,
		"host":             wsHost,
		"port":             wsPort,
		"wss_url":          wssURL,
		"esxi_web_url":     esxiWebURL,
	}, nil
}

type ESXiISOItem struct {
	Datastore string  `json:"datastore"`
	Path      string  `json:"path"`
	Name      string  `json:"name"`
	SizeMB    float64 `json:"size_mb"`
}

func listESXiDatastoreISOs(host ESXiHost, plainPwd, dsName string) ([]ESXiISOItem, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return nil, err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	m := view.NewManager(client.Client)
	dsv, err := m.CreateContainerView(ctx, client.ServiceContent.RootFolder, []string{"Datastore"}, true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dsv.Destroy(ctx) }()

	var dss []mo.Datastore
	if err := dsv.Retrieve(ctx, []string{"Datastore"}, []string{"summary", "browser"}, &dss); err != nil {
		return nil, err
	}

	var out []ESXiISOItem
	for _, d := range dss {
		if dsName != "" && d.Summary.Name != dsName {
			continue
		}
		dsObj := object.NewDatastore(client.Client, d.Self)
		browser, bErr := dsObj.Browser(ctx)
		if bErr != nil || browser == nil {
			continue
		}
		spec := types.HostDatastoreBrowserSearchSpec{
			MatchPattern: []string{"*.iso", "*.ISO"},
			Details: &types.FileQueryFlags{
				FileSize: true,
			},
		}
		task, sErr := browser.SearchDatastoreSubFolders(ctx, fmt.Sprintf("[%s]", d.Summary.Name), &spec)
		if sErr != nil {
			continue
		}
		info, wErr := task.WaitForResult(ctx, nil)
		if wErr != nil || info == nil {
			continue
		}
		arr, ok := info.Result.(types.ArrayOfHostDatastoreBrowserSearchResults)
		if !ok {
			continue
		}
		for _, folder := range arr.HostDatastoreBrowserSearchResults {
			prefix := strings.TrimRight(folder.FolderPath, "/")
			for _, f := range folder.File {
				fi := f.GetFileInfo()
				fullPath := prefix + "/" + fi.Path
				if !strings.HasPrefix(prefix, "[") {
					fullPath = fmt.Sprintf("[%s] %s", d.Summary.Name, strings.TrimLeft(fullPath, "/"))
				}
				out = append(out, ESXiISOItem{
					Datastore: d.Summary.Name,
					Path:      fullPath,
					Name:      fi.Path,
					SizeMB:    round1(float64(fi.FileSize) / (1024 * 1024)),
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func mountESXiVMIso(host ESXiHost, plainPwd, vmRef, isoPath string, eject bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	devices, err := vm.Device(ctx)
	if err != nil {
		return err
	}
	cdrom, err := devices.FindCdrom("")
	if err != nil || cdrom == nil {
		return fmt.Errorf("该虚拟机未配置虚拟光驱 (CD/DVD Drive)")
	}
	if eject || strings.TrimSpace(isoPath) == "" {
		cdrom = devices.EjectIso(cdrom)
	} else {
		cdrom = devices.InsertIso(cdrom, strings.TrimSpace(isoPath))
		if cdrom.Connectable != nil {
			cdrom.Connectable.Connected = true
			cdrom.Connectable.StartConnected = true
		}
	}
	if err := vm.EditDevice(ctx, cdrom); err != nil {
		if isESXiLicenseRestrictedErr(err) {
			return fmt.Errorf("当前 ESXi 为免费版许可证，禁止通过 API 修改光驱挂载")
		}
		return err
	}
	return nil
}

func cloneESXiVM(host ESXiHost, plainPwd, vmRef, newName string, powerOn bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	vm := vmObjectByMoRef(client, vmRef)
	var mvm mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"parent", "resourcePool"}, &mvm); err != nil {
		return err
	}
	if mvm.Parent == nil {
		return fmt.Errorf("无法定位虚拟机所属目录")
	}
	folder := object.NewFolder(client.Client, *mvm.Parent)
	reloc := types.VirtualMachineRelocateSpec{}
	if mvm.ResourcePool != nil {
		reloc.Pool = mvm.ResourcePool
	}
	spec := types.VirtualMachineCloneSpec{
		Location: reloc,
		PowerOn:  powerOn,
		Template: false,
	}
	task, err := vm.Clone(ctx, folder, strings.TrimSpace(newName), spec)
	if err != nil {
		if isESXiLicenseRestrictedErr(err) || strings.Contains(strings.ToLower(err.Error()), "notsupported") {
			return fmt.Errorf("独立 ESXi 宿主机原生不支持在线 CloneVM API（需 vCenter 或授权版支持）")
		}
		return err
	}
	return task.Wait(ctx)
}

type CreateESXiVMParams struct {
	Name       string `json:"name" binding:"required"`
	Datastore  string `json:"datastore" binding:"required"`
	Network    string `json:"network"`
	GuestID    string `json:"guest_id"`
	NumCPU     int32  `json:"num_cpu"`
	MemoryMB   int64  `json:"memory_mb"`
	DiskGB     int64  `json:"disk_gb"`
	ISOPath    string `json:"iso_path"`
	PowerOn    bool   `json:"power_on"`
	Annotation string `json:"annotation"`
}

func createESXiVM(host ESXiHost, plainPwd string, p CreateESXiVMParams) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	client, err := connectESXiClient(ctx, host, plainPwd)
	if err != nil {
		return "", err
	}
	defer func() {
		logoutCtx, logoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logoutCancel()
		_ = client.Logout(logoutCtx)
	}()

	finder := find.NewFinder(client.Client, true)
	dc, err := finder.DefaultDatacenter(ctx)
	if err != nil {
		return "", fmt.Errorf("未找到默认数据中心: %w", err)
	}
	finder.SetDatacenter(dc)

	folders, err := dc.Folders(ctx)
	if err != nil {
		return "", err
	}
	pool, err := finder.DefaultResourcePool(ctx)
	if err != nil {
		return "", fmt.Errorf("未找到默认资源池: %w", err)
	}

	if p.NumCPU <= 0 {
		p.NumCPU = 2
	}
	if p.MemoryMB <= 0 {
		p.MemoryMB = 4096
	}
	if p.DiskGB <= 0 {
		p.DiskGB = 40
	}
	guestID := strings.TrimSpace(p.GuestID)
	if guestID == "" {
		guestID = "centos7_64Guest"
	}
	dsBracket := fmt.Sprintf("[%s]", strings.TrimSpace(p.Datastore))

	scsiKey := int32(-101)
	scsi := &types.VirtualLsiLogicSASController{
		VirtualSCSIController: types.VirtualSCSIController{
			VirtualController: types.VirtualController{
				VirtualDevice: types.VirtualDevice{Key: scsiKey},
				BusNumber:     0,
			},
			SharedBus: types.VirtualSCSISharingNoSharing,
		},
	}
	thin := true
	disk := &types.VirtualDisk{
		VirtualDevice: types.VirtualDevice{
			Key:           -102,
			ControllerKey: scsiKey,
			UnitNumber:    types.NewInt32(0),
			Backing: &types.VirtualDiskFlatVer2BackingInfo{
				VirtualDeviceFileBackingInfo: types.VirtualDeviceFileBackingInfo{
					FileName: dsBracket,
				},
				DiskMode:        string(types.VirtualDiskModePersistent),
				ThinProvisioned: &thin,
			},
		},
		CapacityInKB: p.DiskGB * 1024 * 1024,
	}

	deviceChanges := []types.BaseVirtualDeviceConfigSpec{
		&types.VirtualDeviceConfigSpec{
			Operation: types.VirtualDeviceConfigSpecOperationAdd,
			Device:    scsi,
		},
		&types.VirtualDeviceConfigSpec{
			Operation:     types.VirtualDeviceConfigSpecOperationAdd,
			FileOperation: types.VirtualDeviceConfigSpecFileOperationCreate,
			Device:        disk,
		},
	}

	if netName := strings.TrimSpace(p.Network); netName != "" {
		nic := &types.VirtualVmxnet3{
			VirtualVmxnet: types.VirtualVmxnet{
				VirtualEthernetCard: types.VirtualEthernetCard{
					VirtualDevice: types.VirtualDevice{
						Key: -103,
						Backing: &types.VirtualEthernetCardNetworkBackingInfo{
							VirtualDeviceDeviceBackingInfo: types.VirtualDeviceDeviceBackingInfo{
								DeviceName: netName,
							},
						},
						Connectable: &types.VirtualDeviceConnectInfo{
							StartConnected:    true,
							AllowGuestControl: true,
							Connected:         true,
						},
					},
					AddressType: "generated",
				},
			},
		}
		deviceChanges = append(deviceChanges, &types.VirtualDeviceConfigSpec{
			Operation: types.VirtualDeviceConfigSpecOperationAdd,
			Device:    nic,
		})
	}

	ideKey := int32(200)
	var cdBacking types.BaseVirtualDeviceBackingInfo = &types.VirtualCdromRemoteAtapiBackingInfo{
		VirtualDeviceRemoteDeviceBackingInfo: types.VirtualDeviceRemoteDeviceBackingInfo{
			DeviceName: "",
		},
	}
	connectOnStart := false
	if iso := strings.TrimSpace(p.ISOPath); iso != "" {
		cdBacking = &types.VirtualCdromIsoBackingInfo{
			VirtualDeviceFileBackingInfo: types.VirtualDeviceFileBackingInfo{
				FileName: iso,
			},
		}
		connectOnStart = true
	}
	cdrom := &types.VirtualCdrom{
		VirtualDevice: types.VirtualDevice{
			Key:           -104,
			ControllerKey: ideKey,
			UnitNumber:    types.NewInt32(0),
			Backing:       cdBacking,
			Connectable: &types.VirtualDeviceConnectInfo{
				StartConnected:    connectOnStart,
				AllowGuestControl: true,
				Connected:         connectOnStart,
			},
		},
	}
	deviceChanges = append(deviceChanges, &types.VirtualDeviceConfigSpec{
		Operation: types.VirtualDeviceConfigSpecOperationAdd,
		Device:    cdrom,
	})

	spec := types.VirtualMachineConfigSpec{
		Name:       strings.TrimSpace(p.Name),
		GuestId:    guestID,
		NumCPUs:    p.NumCPU,
		MemoryMB:   p.MemoryMB,
		Annotation: strings.TrimSpace(p.Annotation),
		Files: &types.VirtualMachineFileInfo{
			VmPathName: dsBracket,
		},
		DeviceChange: deviceChanges,
	}

	task, err := folders.VmFolder.CreateVM(ctx, spec, pool, nil)
	if err != nil {
		if isESXiLicenseRestrictedErr(err) {
			return "", fmt.Errorf("当前 ESXi 为免费版许可证，禁止通过 API 创建虚拟机")
		}
		return "", fmt.Errorf("创建虚拟机失败: %w", err)
	}
	info, err := task.WaitForResult(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("创建虚拟机任务失败: %w", err)
	}

	vmRefStr := ""
	if ref, ok := info.Result.(types.ManagedObjectReference); ok {
		vmRefStr = ref.Value
		if p.PowerOn {
			vm := object.NewVirtualMachine(client.Client, ref)
			if pTask, pErr := vm.PowerOn(ctx); pErr == nil {
				_ = pTask.Wait(ctx)
			}
		}
	}
	return vmRefStr, nil
}
