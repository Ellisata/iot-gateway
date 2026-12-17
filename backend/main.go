// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"iot-gateway/backup"
	"iot-gateway/configFile"
	"iot-gateway/i18n"
	"iot-gateway/logger"

	// 推送通道子包空导入：触发各通道在 push.Register 中注册，新增类型在此追加
	_ "iot-gateway/push/influxdb/v3"
	_ "iot-gateway/push/iotdb/v2"
	_ "iot-gateway/push/kafka"
	_ "iot-gateway/push/mqtt"
	_ "iot-gateway/push/opcuaserver"
	_ "iot-gateway/push/tdengine/v3"
	_ "iot-gateway/push/webhook"

	"github.com/Ellisata/iot-gateway-sdk/driversdk"
	"github.com/gin-gonic/gin"
)

func main() {
	// backup / restore 是独立 CLI 子命令：必须在 Windows 服务检测之前解析，
	// 否则以服务方式安装的 exe 永远走不到 CLI 分支。
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "backup", "restore":
			os.Exit(runBackupCLI(os.Args[1:]))
		}
	}

	// Windows 服务模式：由服务控制管理器（SCM）启动时以服务方式运行并阻塞；
	// 非服务环境（终端/调试）走前台模式。
	if runAsWindowsService() {
		return
	}
	runGatewayForeground()
}

// runBackupCLI 加载配置后执行备份/恢复子命令。
//
// 磁盘 default.yaml 损坏时 InitConfig 会 panic（这是网关启动期的既定行为）；
// CLI 把它降级为 cfg=nil，让 `restore --bundle x --db y` 仍能在紧急情况下完成。
func runBackupCLI(args []string) int {
	configFile.SetBuildVersion(version)
	var cfg *configFile.Config
	func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(os.Stderr, "警告: 加载配置失败，CLI 使用内置默认路径（可用 --db / --dir 指定）: %v\n", r)
				cfg = nil
			}
		}()
		configFile.SetDefaultConfig(defaultYAML)
		cfg = configFile.InitConfig()
	}()
	return backup.RunCLI(args, cfg)
}

// runGatewayForeground 前台运行模式：监听 Ctrl+C / SIGTERM 触发优雅停机
func runGatewayForeground() {
	stop := make(chan struct{})
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		logger.Info("received interrupt signal, shutting down...")
		close(stop)
	}()

	if err := runGateway(stop); err != nil {
		logger.Fatal("failed to start server: %v", err)
	}
}

// runGateway 启动完整网关并阻塞运行：
//   - stop 通道关闭时（服务停止 / Ctrl+C）优雅停机：HTTP Shutdown → 引擎按序停止
//   - 服务器致命错误时返回 error
func runGateway(stop <-chan struct{}) error {
	// 1. 加载配置（注入嵌入的 default.yaml，再按优先级合并外部配置）
	configFile.SetDefaultConfig(defaultYAML)
	cfg := configFile.InitConfig()

	// 构建期版本（-X main.version）必须在任何读取网关身份的代码之前注入，
	// 否则身份行会先按配置文件里的旧值落库。
	configFile.SetBuildVersion(version)

	// 2. 初始化日志
	logger.InitLogger(cfg)

	// 2.1 获取数据目录排他锁。
	//
	// 两个作用：阻止同一数据目录跑两个网关实例；让 CLI restore 能可靠判断
	// “服务是否已停止”。锁在 InitDB 之前获取，目录不存在时由它创建。
	gwLock, err := backup.AcquireLock(backup.DataDir(cfg, ""))
	if err != nil {
		return fmt.Errorf("acquire gateway data lock: %w", err)
	}
	defer gwLock.Release()
	logger.Info("gateway data lock acquired: %s", gwLock.Path())

	// 2.2 应用页面/API 上传后暂存的恢复任务。
	//
	// 必须在 InitializeApp（进而 InitDB）之前：此时数据库还没有被打开，可以
	// 安全地替换文件或复制配置表。数据目录锁已在本进程手里，恢复函数不会再
	// 尝试获取；失败只记日志并继续用旧库启动，避免现场变砖。
	if err := backup.ApplyPendingRestore(context.Background(), cfg,
		configFile.ResolveGatewayVersion(cfg)); err != nil {
		logger.Error("pending restore failed, continuing with the existing database: %v", err)
	}

	// 3. 初始化国际化
	i18n.InitI18n()

	logger.Info("application starting... (version %s, plugin APIVersion %d)",
		configFile.ResolveGatewayVersion(cfg), driversdk.APIVersion)
	if strings.ToUpper(cfg.Log.Level) == "DEBUG" {
		gin.SetMode(gin.DebugMode)
	} else if strings.ToUpper(cfg.Log.Level) == "INFO" {
		gin.SetMode(gin.ReleaseMode)
	}

	// 4. Wire 构建完整依赖图
	deps, cleanup := InitializeApp()
	defer cleanup()

	// 规则引擎的读点能力只能在采集引擎构造之后绑定（两者构成 Wire 构造环）。
	// 必须在采集启动前完成：首个 sink 回调到达时就要能判定与读点。
	deps.TriggerEngine.BindCollector(deps.CollectorEngine)
	// 任务引擎的下发能力同样只能延迟绑定：taskengine 是采集 sink 的消费方，
	// 而控制服务反过来依赖采集引擎的活会话，直接构造会形成环。
	// 必须在任务引擎 Start 之前完成，遗留 PENDING 任务的补发才可能成功。
	deps.TaskEngine.BindDispatcher(deps.ControlService)
	// 原生动作（driver.Actioner）经同一个控制服务下发/取消/查询；
	// 绑定失败只影响动作模式任务，点位模式照常工作。
	deps.TaskEngine.BindActionDispatcher(deps.ControlService)
	// 流程引擎的写点与机器人任务能力同样延迟绑定（构造环：collector → sink →
	// flowengine → service → collector）。必须在 FlowEngine.Start 之前完成。
	deps.FlowEngine.BindWriter(deps.ControlService)
	deps.FlowEngine.BindRobotTask(deps.RobotTaskService)
	// 事件触发规则动作类型为 flow 时通过流程服务发起执行。
	deps.TriggerEngine.BindFlowLauncher(deps.FlowService)
	// 流程定时调度到点时同样通过流程服务创建执行。
	deps.FlowEngine.BindScheduleLauncher(deps.FlowService)

	// 5. 启动推送引擎（接收采集数据并推送到各通道）。
	// 先同步完成通道加载，再启动采集：否则采集首轮早于通道就绪时，
	// PushRecords 会因 len(chans)==0 直接 return 而丢弃首轮数据（见 push/engine.go）。
	if err := deps.PushEngine.Start(); err != nil {
		logger.Error("push engine start failed: %v", err)
	}

	// 5.1 启动外部 MQTT 订阅管理器。
	//
	// 必须在推送引擎之后：订阅数据转换完成后直接投递给时序数据库通道，
	// 推送引擎尚未加载通道时入队会被静默丢弃（见 push.Engine.PushRecordsToTimeSeries）。
	// Start 同步加载一次订阅配置，broker 不可达只影响该订阅自身的重连，
	// 不阻塞启动；配置非法只记日志并跳过该条。
	if err := deps.Subscription.Start(); err != nil {
		logger.Error("mqtt subscription manager start failed: %v", err)
	}

	// 5.2 启动大盘遥测采样器。
	//
	// 越早启动越好：趋势图的横轴从「本次运行」开始，晚启动只会让前几分钟
	// 永远缺采样点。采样器只读各组件状态，不改变任何启动顺序。
	deps.DashboardSampler.Start()

	// 5.3 启动 SQLite WAL 定期维护（先 PASSIVE 合并，确认无读者后再 TRUNCATE）。
	//
	// 只是维护型 PRAGMA，不改变任何业务启动顺序；首次执行在一个间隔之后，
	// 启动期的迁移写入由 SQLite 自己的 wal_autocheckpoint 兜底。
	deps.WALCheckpointer.Start()

	// 5.4 启动本机备份：定时 full 调度 + 配置变更防抖 config。
	//
	// 放在数据库初始化之后：首次备份会延迟 backup.startupDelayMinutes，
	// 确保迁移与首轮配置已稳定。快照走独立连接，不占用主库唯一写连接。
	// backup.enabled=false 时 Start/Stop 都是静默 no-op。
	deps.BackupManager.Start()

	// 6. 启动报警通知器（把报警推送到钉钉/企微/飞书等 Webhook）。
	//
	// 必须在报警巡检与采集引擎之前启动：Dispatcher 未启动时 Notify 会把事件
	// 直接计为丢弃（见 notify.Dispatcher.Notify 的 running 判定），
	// 启动窗口内产生的报警就发不出去了。
	// Start 内部同步加载一次 alarm_webhook 配置，失败只记日志、不中断启动。
	if err := deps.AlarmNotifier.Start(); err != nil {
		logger.Error("alarm notifier start failed: %v", err)
	}

	// 7. 启动推送通道断联报警巡检器（依赖通道已加载）
	deps.AlarmMonitor.Start()

	// 8. 启动外部协议驱动管理器（进程外插件）。
	//
	// 必须在采集引擎之前启动：插件驱动要先完成注册，采集引擎建任务时
	// 才能为使用插件协议的设备创建驱动；否则这些设备在首轮会被判为
	// 「协议不支持」而跳过（该跳过是非致命的，见 collector.newGatewayTask）。
	//
	// 默认关闭（plugin.enabled=false），此时 Start 是静默无操作。
	if err := deps.DriverManager.Start(); err != nil {
		logger.Error("driver plugin manager start failed: %v", err)
	}

	// 8.1 启动事件触发规则引擎。
	//
	// 必须在采集引擎之前：第一条采集记录到达时规则集合已经就绪。
	// 读点能力已在步骤 4 绑定；推送引擎也已启动，触发结果可以直接入队。
	// 加载失败只记日志，不影响采集（规则页仍可修改后由 watcher/Refresh 生效）。
	if err := deps.TriggerEngine.Start(); err != nil {
		logger.Error("trigger rule engine start failed: %v", err)
	}

	// 8.2 启动机器人任务引擎。
	//
	// 与规则引擎同位置：采集记录到达时任务索引已就绪。启动后先判掉上一进程
	// 遗留的 RUNNING 任务，PENDING 任务等采集与插件就绪后由周期扫描补发，
	// 不在启动瞬间下发（否则会因设备尚未连接而被判失败）。
	if err := deps.TaskEngine.Start(); err != nil {
		logger.Error("robot task engine start failed: %v", err)
	}

	// 8.3 启动流程调度引擎（任务调度引擎）。
	//
	// 在任务引擎之后启动：robot_task 步骤会调用机器人任务服务提交执行。
	// 启动后先对账上一进程遗留的 RUNNING 执行（robot_task 步骤按外部句柄恢复
	// 跟踪，其余判失败并走失败分支），新提交的 PENDING 执行由调度循环推进。
	if err := deps.FlowEngine.Start(); err != nil {
		logger.Error("flow engine start failed: %v", err)
	}

	// 9. 启动采集引擎
	go func() {
		if err := deps.CollectorEngine.Start(); err != nil {
			logger.Error("collection engine start failed: %v", err)
		}
	}()

	// 10. 启动局域网自动发现广播器（UDP 广播 + 探询应答）。
	//
	// 不依赖任何引擎，放哪儿都行；失败只影响管理平台能否自动发现本网关，
	// 完全不影响采集与上报 —— 与 DriverManager 一样只记日志，不中断启动。
	// 常见失败是发现端口被占（同主机跑了第二个实例），见 default.yaml 的说明。
	//
	// discovery.enabled=false 时是静默无操作。
	if err := deps.Discovery.Start(); err != nil {
		logger.Error("lan discovery start failed: %v", err)
	}

	// 停止顺序（LIFO，从后往前注册）：自动发现 → 报警巡检 → 采集 → 规则引擎 →
	// 订阅 → 推送 → 设备扫描 → 插件管理器 → 报警通知器。
	//
	// Discovery 很早停止：网关一开始停机就先安静下来，而不是继续广播自己。
	// 采集最先于「规则/订阅/推送」停止：不再有新的轮询与 sink 回调。
	// 规则引擎随后停止：此时不会再有新的触发读，但推送仍可接收它已入队的结果。
	// DeviceScan 在插件管理器之前停止：在飞探测要赶在插件退役前收尾。
	// DriverManager 最后停：那时采集与扫描都已完全停止，杀插件进程才安全。
	defer deps.AlarmNotifier.Stop()
	defer deps.DriverManager.Stop()
	// DeviceScan 注册在 DriverManager 之后，因此比它先停止。
	defer deps.DeviceScan.Stop()
	// 以下四个的注册顺序是反的，执行顺序才是正的：Push → Subscription → Trigger → Collector。
	// PushEngine 最先注册（最后执行）：排空所有已入队批次，包括规则引擎刚推入的。
	defer deps.PushEngine.Stop()
	// Subscription 在 Push 之后注册（比 Push 先停）：先断开订阅、不再产生外部记录。
	defer deps.Subscription.Stop()
	// TriggerEngine 在 Subscription 之后注册（比订阅先停）：触发读点停止。
	defer deps.TriggerEngine.Stop()
	// TaskEngine 在 TriggerEngine 之后注册（比规则引擎先停）：此时采集已停，
	// 不再有状态回灌；在飞的下发请求最多等一次控制调用超时。
	defer deps.TaskEngine.Stop()
	// FlowEngine 在 TaskEngine 之后注册（比任务引擎先停）：先停流程推进，不再
	// 提交新的机器人任务；任务引擎继续跟踪已在设备上执行的机器人任务。
	defer deps.FlowEngine.Stop()
	// CollectorEngine 最后注册（最先执行）：停轮询与 sink 回调，规则/任务引擎不再收到新样本。
	defer deps.CollectorEngine.Stop()
	defer deps.AlarmMonitor.Stop()
	defer deps.Discovery.Stop()
	// RuntimeConfig 注册在靠后位置，因此很早就执行：先关掉「运行开关」的更新入口，
	// 避免停机过程中还有请求把刚停掉的 discovery 重新拉起来。
	defer deps.RuntimeConfig.Close()
	// 采样器最后注册、最先停止：停机过程中不再往趋势里写入半停机状态的采样点。
	defer deps.DashboardSampler.Stop()
	// WAL 维护器注册在最后，因此比采样器**更先**停止：停机期间不再发起新的
	// checkpoint 去抢唯一的那条数据库连接，后续排空 outbox / 停采集的写入不会
	// 撞上一次等待读者的 TRUNCATE（最长 busy_timeout=5s）。
	defer deps.WALCheckpointer.Stop()
	// 备份管理器注册在最后，因此**最先停止**：停机一开始就不再发起新的快照
	// 或配置变更备份，避免与 outbox 排空、引擎停止争抢同一份数据文件（快照
	// 本身是独立连接，但没必要在停机窗口里做无意义的重活）。
	defer deps.BackupManager.Stop()

	// 10. 启动 HTTP 服务器。使用 http.Server 而非 gin 的 Run，以便服务模式下优雅停机。
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: deps.Engine,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("server starting on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-stop:
		logger.Info("shutting down...")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("server shutdown: %v", err)
		}
		return nil
	}
}
