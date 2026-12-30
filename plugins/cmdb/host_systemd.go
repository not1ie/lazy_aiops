package cmdb

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var safeSystemdUnitRe = regexp.MustCompile(`^[a-zA-Z0-9._@:-]{1,128}$`)

type systemdServiceItem struct {
	Name        string `json:"name"`
	LoadState   string `json:"load_state"`
	ActiveState string `json:"active_state"` // active | inactive | failed | activating
	SubState    string `json:"sub_state"`    // running | exited | dead | failed
	Enabled     string `json:"enabled"`      // enabled | disabled | static | unknown
	Description string `json:"description"`
	Manager     string `json:"manager"` // systemd | sysvinit
	IsCustom    bool   `json:"is_custom"`
}

func isLikelyAppService(name string) bool {
	n := strings.ToLower(name)
	for _, kw := range []string{
		"nginx", "httpd", "apache", "tomcat", "java", "mysql", "mariadb", "redis",
		"mongo", "postgres", "kafka", "zookeeper", "elasticsearch", "docker", "containerd",
		"kubelet", "nacos", "rabbitmq", "minio", "node", "pm2", "gunicorn", "uwsgi",
		"supervisor", "haproxy", "keepalived", "prometheus", "grafana", "zabbix", "app", "api", "web", "srv",
	} {
		if strings.Contains(n, kw) {
			return true
		}
	}
	return false
}

// ListHostSystemdServices 列出主机上的 systemd（或兼容 CentOS 6 sysvinit）服务及实时状态
func (h *HostHandler) ListHostSystemdServices(c *gin.Context) {
	id := c.Param("id")
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	const sep = "===LAZY_SVC_SEC==="
	script := `sh -c '
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  echo "` + sep + `MODE"
  echo "systemd"
  echo "` + sep + `UNITS"
  systemctl list-units --type=service --all --no-pager --no-legend --plain 2>/dev/null | head -n 400
  echo "` + sep + `FILES"
  systemctl list-unit-files --type=service --no-pager --no-legend 2>/dev/null | head -n 400
  echo "` + sep + `CUSTOM"
  ls -1 /etc/systemd/system/*.service 2>/dev/null | xargs -r -n1 basename 2>/dev/null || true
else
  echo "` + sep + `MODE"
  echo "sysvinit"
  echo "` + sep + `SYSV"
  for s in /etc/init.d/*; do
    [ -x "$s" ] && [ -f "$s" ] || continue
    bn=$(basename "$s")
    case "$bn" in functions|halt|killall|single|README*) continue ;; esac
    st=$("$s" status >/dev/null 2>&1 && echo "active" || echo "inactive")
    en=$(chkconfig --list "$bn" 2>/dev/null | grep -q "3:on" && echo "enabled" || echo "disabled")
    echo "$bn|$st|$en"
  done | head -n 120
fi
'`

	res := h.execSingleHost(host, script, 25*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{
			"code":    502,
			"message": "获取主机服务列表失败: " + firstNonEmpty(res.Error, res.Stderr, "SSH 连接失败"),
		})
		return
	}

	sections := map[string]string{}
	for _, p := range strings.Split(res.Stdout, sep) {
		p = strings.TrimLeft(p, "\r\n")
		if p == "" {
			continue
		}
		idx := strings.IndexByte(p, '\n')
		if idx < 0 {
			continue
		}
		sections[strings.TrimSpace(p[:idx])] = strings.TrimSpace(p[idx+1:])
	}

	mode := strings.TrimSpace(sections["MODE"])
	var list []systemdServiceItem

	if mode == "systemd" {
		enabledMap := map[string]string{}
		for _, line := range strings.Split(sections["FILES"], "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				enabledMap[strings.TrimSuffix(f[0], ".service")] = f[1]
			}
		}
		customSet := map[string]bool{}
		for _, line := range strings.Split(sections["CUSTOM"], "\n") {
			if n := strings.TrimSuffix(strings.TrimSpace(line), ".service"); n != "" {
				customSet[n] = true
			}
		}
		seen := map[string]bool{}
		for _, line := range strings.Split(sections["UNITS"], "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			// 去掉可能出现的前导 ● 字符
			line = strings.TrimLeft(line, "●* ")
			f := strings.Fields(line)
			if len(f) < 4 {
				continue
			}
			name := strings.TrimSuffix(f[0], ".service")
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			desc := ""
			if len(f) > 4 {
				desc = strings.Join(f[4:], " ")
			}
			en := enabledMap[name]
			if en == "" {
				en = "unknown"
			}
			list = append(list, systemdServiceItem{
				Name:        name,
				LoadState:   f[1],
				ActiveState: f[2],
				SubState:    f[3],
				Enabled:     en,
				Description: desc,
				Manager:     "systemd",
				IsCustom:    customSet[name] || isLikelyAppService(name),
			})
		}
	} else {
		for _, line := range strings.Split(sections["SYSV"], "\n") {
			parts := strings.Split(strings.TrimSpace(line), "|")
			if len(parts) < 3 || parts[0] == "" {
				continue
			}
			sub := "dead"
			if parts[1] == "active" {
				sub = "running"
			}
			list = append(list, systemdServiceItem{
				Name:        parts[0],
				LoadState:   "loaded",
				ActiveState: parts[1],
				SubState:    sub,
				Enabled:     parts[2],
				Description: "SysVinit 服务 (/etc/init.d/" + parts[0] + ")",
				Manager:     "sysvinit",
				IsCustom:    isLikelyAppService(parts[0]),
			})
		}
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].IsCustom != list[j].IsCustom {
			return list[i].IsCustom
		}
		if list[i].ActiveState != list[j].ActiveState {
			if list[i].ActiveState == "failed" {
				return true
			}
			if list[j].ActiveState == "failed" {
				return false
			}
			if list[i].ActiveState == "active" {
				return true
			}
			if list[j].ActiveState == "active" {
				return false
			}
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})

	activeCnt, failedCnt, customCnt := 0, 0, 0
	for _, it := range list {
		if it.ActiveState == "active" {
			activeCnt++
		} else if it.ActiveState == "failed" {
			failedCnt++
		}
		if it.IsCustom {
			customCnt++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"host_id":      host.ID,
			"host_name":    host.Name,
			"host_ip":      host.IP,
			"manager":      firstNonEmpty(mode, "systemd"),
			"total":        len(list),
			"active_count": activeCnt,
			"failed_count": failedCnt,
			"custom_count": customCnt,
			"services":     list,
		},
	})
}

// ControlHostSystemdService 启动/停止/重启/重载/开关自启指定服务
func (h *HostHandler) ControlHostSystemdService(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Service string `json:"service" binding:"required"`
		Action  string `json:"action" binding:"required"` // start | stop | restart | reload | enable | disable
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}
	svc := strings.TrimSuffix(strings.TrimSpace(req.Service), ".service")
	if !safeSystemdUnitRe.MatchString(svc) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "服务名称包含非法字符"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	actionLabels := map[string]string{
		"start":   "启动",
		"stop":    "停止",
		"restart": "重启",
		"reload":  "重载配置",
		"enable":  "开启开机自启",
		"disable": "关闭开机自启",
	}
	label, ok := actionLabels[act]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "不支持的操作类型"})
		return
	}

	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	escSvc := escapeLogSingleQuote(svc)
	var cmd string
	if act == "enable" || act == "disable" {
		chkAct := "on"
		if act == "disable" {
			chkAct = "off"
		}
		cmd = fmt.Sprintf(`sh -c 'if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then systemctl %s '%s' 2>&1; else chkconfig '%s' %s 2>&1; fi'`, act, escSvc, escSvc, chkAct)
	} else {
		cmd = fmt.Sprintf(`sh -c 'if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then systemctl %s '%s' 2>&1 && systemctl is-active '%s' 2>&1 || true; else service '%s' %s 2>&1; fi'`, act, escSvc, escSvc, escSvc, act)
	}

	res := h.execSingleHost(host, cmd, 30*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": fmt.Sprintf("服务 %s %s失败: %s", svc, label, firstNonEmpty(res.Stderr, res.Error, res.Stdout)),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": fmt.Sprintf("已在 %s 对服务 %s 执行「%s」", host.Name, svc, label),
		"data":    gin.H{"output": strings.TrimSpace(res.Stdout), "duration_ms": res.DurationMs},
	})
}

// GetHostSystemdServiceDetail 查看服务详细状态、Unit 配置文件与最近日志
func (h *HostHandler) GetHostSystemdServiceDetail(c *gin.Context) {
	id := c.Param("id")
	svc := strings.TrimSuffix(strings.TrimSpace(c.Query("service")), ".service")
	if !safeSystemdUnitRe.MatchString(svc) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "服务名称不合法"})
		return
	}
	var host Host
	if err := h.db.Preload("Credential").First(&host, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "主机资产不存在"})
		return
	}

	const sep = "===LAZY_SVCD==="
	escSvc := escapeLogSingleQuote(svc)
	script := fmt.Sprintf(`sh -c '
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  echo "%sSTATUS"
  systemctl status '%s' --no-pager -l 2>&1 | head -n 45 || true
  echo "%sUNIT"
  systemctl cat '%s' --no-pager 2>&1 | head -n 120 || true
  echo "%sLOGS"
  journalctl -u '%s' -n 120 --no-pager 2>&1 || true
else
  echo "%sSTATUS"
  service '%s' status 2>&1 || true
  echo "%sUNIT"
  head -n 120 "/etc/init.d/%s" 2>&1 || true
  echo "%sLOGS"
  grep -i '%s' /var/log/messages 2>/dev/null | tail -n 80 || true
fi
'`, sep, escSvc, sep, escSvc, sep, escSvc, sep, escSvc, sep, escSvc, sep, escSvc)

	res := h.execSingleHost(host, script, 20*time.Second)
	if res.Status != "success" {
		c.JSON(http.StatusBadGateway, gin.H{"code": 502, "message": "获取服务详情失败: " + firstNonEmpty(res.Error, res.Stderr)})
		return
	}

	sections := map[string]string{}
	for _, p := range strings.Split(res.Stdout, sep) {
		p = strings.TrimLeft(p, "\r\n")
		if p == "" {
			continue
		}
		idx := strings.IndexByte(p, '\n')
		if idx < 0 {
			continue
		}
		sections[strings.TrimSpace(p[:idx])] = strings.TrimSpace(p[idx+1:])
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"data": gin.H{
			"service":     svc,
			"status_text": sections["STATUS"],
			"unit_file":   sections["UNIT"],
			"logs":        sections["LOGS"],
			"checked_at":  time.Now().Format("15:04:05"),
		},
	})
}
