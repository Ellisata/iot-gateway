// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"iot-gateway/appError"
	"iot-gateway/constants"
	"iot-gateway/enums"
	"iot-gateway/excelutil"
	"iot-gateway/logger"
	"iot-gateway/mappingdsl"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
	"iot-gateway/response"
)

// DeviceAddressService 设备地址服务
type DeviceAddressService struct {
	sqliteDB *gorm.DB
	// alarmService 仅用于删除点位时清掉它的活跃质量报警（见 DeleteDeviceAddress
	// 的说明）。可为 nil（测试里常这么构造）。
	alarmService *AlarmService
}

// NewDeviceAddressService 创建设备地址服务
func NewDeviceAddressService(sqliteDB *gorm.DB, alarmService *AlarmService) *DeviceAddressService {
	return &DeviceAddressService{sqliteDB: sqliteDB, alarmService: alarmService}
}

// CreateDeviceAddress 创建设备地址
func (s *DeviceAddressService) CreateDeviceAddress(ctx context.Context, req *dto.CreateDeviceAddressDTO) error {
	db := s.sqliteDB.WithContext(ctx)

	// 检查设备是否存在
	var device po.Device
	if err := db.Where("id = ?", req.DeviceID).First(&device).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return appError.NewAppErrorCtx(enums.DeviceNotExistsEnum.GetCode(), enums.DeviceNotExistsEnum.GetMessage(), enums.DeviceNotExistsEnum.GetMsgKey())
		}
		return err
	}

	// 检查地址名称是否已存在
	var existing po.DeviceAddress
	if err := db.Where("device_id = ? AND name = ?", req.DeviceID, req.Name).First(&existing).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	if existing.ID != "" {
		return appError.NewAppErrorCtx(enums.DeviceAddressExistsEnum.GetCode(), enums.DeviceAddressExistsEnum.GetMessage(), enums.DeviceAddressExistsEnum.GetMsgKey())
	}

	// 解析数据类型：commonDataType 为通用类型名，data_type 存协议内部类型名
	common := req.CommonDataType
	if common == "" {
		common = req.DataType // 兼容旧请求：直接传通用类型名
	}
	if common == "" {
		return appError.NewAppErrorCtx(enums.ParamValidEnum.GetCode(), "数据类型不能为空", enums.ParamValidEnum.GetMsgKey())
	}
	protocolName := s.getProtocolName(ctx, device.ProtocolID)
	internal, err := s.resolveDataType(protocolName, common)
	if err != nil {
		return err
	}

	// 物模型属性绑定：属性存在，且点位读写权限覆盖属性读写模式（与设备所属模型无关）。
	// 数据类型只是属性的说明，不参与绑定校验。
	if err := s.validatePropertyBinding(ctx, req.PropertyID, req.RwPermission, false); err != nil {
		return err
	}
	if err := ensurePropertySinglePoint(ctx, db, req.PropertyID, ""); err != nil {
		return err
	}

	// 采集组绑定：非空时必须属于同一设备。
	groupID := strings.TrimSpace(req.GroupID)
	if err := s.validateGroupBinding(ctx, db, req.DeviceID, groupID); err != nil {
		return err
	}

	kind := kindOfAddressType(protocolName, internal)

	// 报警条件校验：可用比较符由数据类型的 Kind 决定（矩阵见 driver.OperatorsForKind）
	enabled, op, values := thresholdFields(req.Threshold)
	if err := validateAddressThreshold(enabled, op, values, kind); err != nil {
		return err
	}

	// 工程量变换：只允许归一小集合，且缩放/取整只能配在数值点位上。
	transforms, err := parseAddressTransforms(req.Transform)
	if err != nil {
		return err
	}
	if err := validateAddressTransforms(transforms, kind); err != nil {
		return err
	}

	// 点位级布局：空串表示跟随设备配置，非空按**值宽度**校验（16/32/64 位各有
	// 自己的一组布局名，字符串只支持寄存器内字节交换）。
	byteOrderLayout, err := s.normalizeAddressLayout(req.ByteOrderLayout, protocolName, internal)
	if err != nil {
		return err
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	addr := &po.DeviceAddress{
		DeviceID:         req.DeviceID,
		Name:             req.Name,
		Label:            req.Label,
		CommonDataType:   common,
		DataType:         internal,
		ByteOrderLayout:  byteOrderLayout,
		RwPermission:     req.RwPermission,
		PropertyID:       strings.TrimSpace(req.PropertyID),
		GroupID:          groupID,
		ScanFrequency:    req.ScanFrequency,
		Description:      req.Description,
		Status:           1,
		ThresholdEnabled: boolToInt(enabled),
		ThresholdOp:      op,
		ThresholdValue:   marshalThresholdValues(values),
		TransformJSON:    marshalAddressTransforms(transforms),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if addr.ScanFrequency <= 0 {
		addr.ScanFrequency = 1000
	}

	if err := db.Create(addr).Error; err != nil {
		return err
	}
	return nil
}

// addressLayoutsBySize 各值宽度支持的布局名，与驱动
// iot-gateway-drivers/internal/layout 的排列表一一对应（Modbus 与 FINS 共用）。
// size 0 代表 string（动态长度，只支持字内字节交换）。
//
// **按宽度分组是刻意的**：把 32 位的 BADC 套到 8 字节会得到 FEHGBADC 这种
// 没有任何厂商使用的排列，而 64 位常见的「字顺序整体反转」（GHEFCDAB）与
// 「字内交换 + 相邻字对交换」（DCBAHGFE）都要能表达。布局名写清楚排列本身，
// 宽度决定可选集合。
var addressLayoutsBySize = map[int][]string{
	0: {DriverLayoutABCD, DriverLayoutBADC}, // string
	2: {DriverLayoutABCD, DriverLayoutBADC},
	4: {DriverLayoutABCD, DriverLayoutCDAB, DriverLayoutBADC, DriverLayoutDCBA},
	8: {
		DriverLayoutABCDEFGH, DriverLayoutCDABGHEF, DriverLayoutBADCFEHG,
		DriverLayoutHGFEDCBA, DriverLayoutGHEFCDAB, DriverLayoutDCBAHGFE,
	},
}

// layoutCapableScopes 哪些协议 scope 的驱动实现了点位级布局，以及允许的值宽度
// （0 = string）。驱动不通过线协议上报这项能力，宿主只能在这里登记：名单外的
// 协议保存非空布局时直接拒绝，避免「能存、驱动却静默忽略」。
//
// 目前只有 Modbus 与欧姆龙 FINS。新增支持者时必须确认驱动侧真的实现了读写两条
// 路径（Modbus 见 modbusdrv/layout.go，FINS 见 finsdrv/parser.go/write.go）。
var layoutCapableScopes = map[string]map[int]bool{
	"modbus": {0: true, 2: true, 4: true, 8: true},
	// FINS 的 bool/uint8/int8（size 1）与位地址没有排列可言，字符串跨字重排
	// 也没有公认语义 —— 这几类只能跟随设备配置。
	"fins": {2: true, 4: true, 8: true},
}

// 布局名的唯一真源在驱动侧（iot-gateway-drivers/internal/layout）；后端只做
// 校验与展示，因此这里只保留字符串常量。改布局集合必须同时改该共享包与前端下拉。
const (
	DriverLayoutABCD     = "ABCD"
	DriverLayoutCDAB     = "CDAB"
	DriverLayoutBADC     = "BADC"
	DriverLayoutDCBA     = "DCBA"
	DriverLayoutABCDEFGH = "ABCDEFGH"
	DriverLayoutCDABGHEF = "CDABGHEF"
	DriverLayoutBADCFEHG = "BADCFEHG"
	DriverLayoutHGFEDCBA = "HGFEDCBA"
	DriverLayoutGHEFCDAB = "GHEFCDAB"
	DriverLayoutDCBAHGFE = "DCBAHGFE"
)

// addressLayoutOptions 导入模板下拉的布局全集（按宽度顺序排列，便于阅读）。
var addressLayoutOptions = []string{
	DriverLayoutABCD, DriverLayoutBADC,
	DriverLayoutCDAB, DriverLayoutDCBA,
	DriverLayoutABCDEFGH, DriverLayoutCDABGHEF, DriverLayoutBADCFEHG,
	DriverLayoutHGFEDCBA, DriverLayoutGHEFCDAB, DriverLayoutDCBAHGFE,
}

// addressTypeSize 返回协议内部类型的字节宽度。0 = string（动态长度），
// -1 = 类型未注册（调用方已 resolveDataType 成功时不应出现）。
func addressTypeSize(protocolName, internalType string) int {
	dt, ok := driver.GetTypeRegistry().ForProtocol(driver.ScopeOf(protocolName)).Get(internalType)
	if !ok {
		return -1
	}
	return dt.Size
}

// addressSizeLabel 把宽度转成用户能看懂的说法（错误文案用）。
func addressSizeLabel(size int) string {
	switch size {
	case 0:
		return "字符串"
	case 2:
		return "16 位"
	case 4:
		return "32 位"
	case 8:
		return "64 位"
	case -1:
		return "未知类型"
	default:
		return fmt.Sprintf("%d 字节", size)
	}
}

// resolveAddressLayout 归一布局名并按宽度校验。返回空串表示跟随设备配置。
// 失败时 reason 非空，直接面向用户（保存接口报错与导入行内原因共用）。
//
// **必须在保存时拒绝不匹配的取值**：驱动对不适用的布局会报解析失败，若放过去，
// 症状是「点位能采、值却错了」或整点质量码变坏，现场几乎无法从数据本身看出问题。
func resolveAddressLayout(raw string, size int) (layout, reason string) {
	v := strings.ToUpper(strings.TrimSpace(raw))
	switch v {
	case "", "跟随设备", "DEVICE", "DEFAULT":
		return "", ""
	}
	allowed, ok := addressLayoutsBySize[size]
	if !ok {
		return "", fmt.Sprintf("当前数据类型（%s）不支持布局配置，请留空跟随设备配置", addressSizeLabel(size))
	}
	for _, l := range allowed {
		if v == l {
			return v, ""
		}
	}
	return "", fmt.Sprintf("布局 %s 不适用于该数据类型（%s），可选：%s",
		v, addressSizeLabel(size), strings.Join(allowed, " / "))
}

// resolveAddressLayoutForScope 在宽度校验之外再校验协议能力。
//
// 顺序是刻意的：先按宽度判定「这个布局名是否适用于该类型的宽度」，再判定
// 「该协议是否支持点位级布局」。空串（跟随设备）在任何协议上都放行 —— 存量
// 点位要能原样保存、也能把不受支持的布局清掉。
func resolveAddressLayoutForScope(raw, scope, protocolLabel string, size int) (layout, reason string) {
	layout, reason = resolveAddressLayout(raw, size)
	if reason != "" || layout == "" {
		return layout, reason
	}

	label := strings.TrimSpace(protocolLabel)
	if label == "" {
		label = "当前协议"
	}
	sizes, ok := layoutCapableScopes[strings.ToLower(scope)]
	if !ok {
		return "", fmt.Sprintf("%s 不支持点位级字节序布局，请留空跟随设备配置", label)
	}
	if !sizes[size] {
		if size == 0 {
			return "", fmt.Sprintf("%s 的字符串点位不支持点位级布局，请留空跟随设备配置", label)
		}
		return "", fmt.Sprintf("%s 的%s数据类型不支持点位级布局，请留空跟随设备配置", label, addressSizeLabel(size))
	}
	return layout, ""
}

// normalizeAddressLayout 服务层包装：把 resolveAddressLayoutForScope 的 reason
// 转成业务错误。
func (s *DeviceAddressService) normalizeAddressLayout(raw, protocolName, internalType string) (string, error) {
	layout, reason := resolveAddressLayoutForScope(raw, driver.ScopeOf(protocolName), protocolName,
		addressTypeSize(protocolName, internalType))
	if reason != "" {
		return "", appError.NewAppErrorCtx(enums.ParamValidEnum.GetCode(), reason, enums.ParamValidEnum.GetMsgKey())
	}
	return layout, nil
}

// thresholdFields 把请求里的条件配置解成 (启用, 算子, 操作数)；Threshold 为 nil 时取零值。
func thresholdFields(t *dto.DeviceAddressThresholdDTO) (bool, string, []string) {
	if t == nil {
		return false, "", nil
	}
	op := ""
	if t.Op != nil {
		op = strings.TrimSpace(*t.Op)
	}
	return t.Enabled != nil && *t.Enabled == 1, op, t.Values
}

// kindOfAddressType 查某协议下的内部数据类型名对应的 Kind（查不到返回空串）。
// 协议/类型查不到时返回空串：判不了就不放行，避免配出一个永不生效的报警条件。
func kindOfAddressType(protocolName, internalType string) string {
	return driver.GetTypeRegistry().ForProtocol(driver.ScopeOf(protocolName)).KindOf(internalType)
}

// ensurePropertySinglePoint 属性与设备点位是 1 对 1：一个属性只能绑一个点位。
//
// 从点位侧绑定时同样要守住这条规则，否则「点位页选属性」可以绕开属性表单
// 造出多绑。迁移 027 的部分唯一索引约束的是 (device_id, property_id)，
// 它是这条规则的真子集；这里先给出可读业务错误，避免 SQLite 的 UNIQUE
// constraint 文案直接冒到界面上。excludeAddressID 用于更新时排除当前点位自身。
func ensurePropertySinglePoint(ctx context.Context, db *gorm.DB, propertyID, excludeAddressID string) error {
	propertyID = strings.TrimSpace(propertyID)
	if propertyID == "" {
		return nil
	}
	q := db.WithContext(ctx).Model(&po.DeviceAddress{}).
		Where("property_id = ?", propertyID)
	if excludeAddressID != "" {
		q = q.Where("id <> ?", excludeAddressID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return appError.NewAppErrorCtx(enums.ThingModelPropertySinglePointEnum.GetCode(),
			enums.ThingModelPropertySinglePointEnum.GetMessage(),
			enums.ThingModelPropertySinglePointEnum.GetMsgKey())
	}
	return nil
}

// validatePropertyBinding 校验点位绑定物模型属性的两项前提：
// 属性存在、点位读写权限覆盖属性读写模式。
//
// 属性的 kind 只作为语义说明，不参与绑定校验 —— 采集记录的类型始终由点位自身的
// data_type 决定，属性类型与点位类型不一致不影响数据链路。
//
// 属性与设备之间没有绑定关系：任意设备的点位都可以绑定任意模型下的属性。
//
// allowDisabled 用于「既有绑定」：模型或属性后来被停用，不应阻止用户保存该点位的
// 其它字段（改名/改阈值）。新建绑定或换绑时传 false，要求模型与属性都处于启用状态。
func (s *DeviceAddressService) validatePropertyBinding(
	ctx context.Context,
	propertyID, addressRW string,
	allowDisabled bool,
) error {
	return validatePropertyBindingDB(ctx, s.sqliteDB, propertyID, addressRW, allowDisabled)
}

// validatePropertyBindingDB 是 validatePropertyBinding 的事务版本：
// 开放接口的设备批量 upsert 在同一个事务里先写设备再绑点位，不能另起连接查询。
func validatePropertyBindingDB(
	ctx context.Context,
	db *gorm.DB,
	propertyID, addressRW string,
	allowDisabled bool,
) error {
	propertyID = strings.TrimSpace(propertyID)
	if propertyID == "" {
		return nil
	}

	var property po.ThingModelProperty
	if err := db.WithContext(ctx).Where("id = ?", propertyID).First(&property).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return appError.NewAppErrorCtx(enums.ThingModelPropertyNotExistsEnum.GetCode(),
				enums.ThingModelPropertyNotExistsEnum.GetMessage(), enums.ThingModelPropertyNotExistsEnum.GetMsgKey())
		}
		return err
	}
	if !allowDisabled {
		if property.Status != 1 {
			return appError.NewAppErrorCtx(enums.ThingModelPropertyDisabledEnum.GetCode(),
				enums.ThingModelPropertyDisabledEnum.GetMessage(), enums.ThingModelPropertyDisabledEnum.GetMsgKey())
		}
		var model po.ThingModel
		if err := db.WithContext(ctx).Where("id = ?", property.ModelID).First(&model).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return appError.NewAppErrorCtx(enums.ThingModelBindingMismatchEnum.GetCode(),
					enums.ThingModelBindingMismatchEnum.GetMessage(), enums.ThingModelBindingMismatchEnum.GetMsgKey())
			}
			return err
		}
		if model.Status != 1 {
			return appError.NewAppErrorCtx(enums.ThingModelDisabledEnum.GetCode(),
				enums.ThingModelDisabledEnum.GetMessage(), enums.ThingModelDisabledEnum.GetMsgKey())
		}
	}

	if !accessCovers(addressRW, property.AccessMode) {
		return appError.NewAppErrorCtx(enums.ThingModelAccessMismatchEnum.GetCode(),
			enums.ThingModelAccessMismatchEnum.GetMessage(), enums.ThingModelAccessMismatchEnum.GetMsgKey())
	}
	return nil
}

// accessCovers 报告点位读写权限是否覆盖属性的读写模式。
// RW 覆盖全部；R 只覆盖只读属性；W 只覆盖只写属性。
func accessCovers(addressRW, propertyAccess string) bool {
	switch addressRW {
	case "RW":
		return true
	case "R":
		return propertyAccess == "R"
	case "W":
		return propertyAccess == "W"
	default:
		return false
	}
}

// validateAddressThreshold 校验报警条件（纯函数，便于单测）。
//
// kind 由调用方按点位的协议内部类型算出（driver.KindXxx）。可用比较符集合来自
// driver.OperatorsForKind —— 那是前后端与采集判定共用的唯一真源，这里不另写一份。
//
// 未启用时**不做任何检查**：算子与操作数照常持久化，运维关掉开关再打开不该丢掉配置。
func validateAddressThreshold(enabled bool, op string, values []string, kind string) error {
	if !enabled {
		return nil
	}
	paramErr := func(msg string) error {
		return appError.NewAppErrorCtx(enums.ParamValidEnum.GetCode(), msg, enums.ParamValidEnum.GetMsgKey())
	}

	if kind == driver.KindTime {
		// 时间值比较几乎总是想表达"多久没更新了"，那比的是当前时间、不是配置的边界，
		// 是另一个功能。显式拒绝好过给一个语义可疑的开关。
		return paramErr("时间类型不支持报警条件（如需「数据陈旧」告警请另提需求）")
	}
	if kind == "" {
		return paramErr("该数据类型不支持报警条件（无法识别其数据类型类别）")
	}
	if op == "" {
		return paramErr("启用报警条件时必须选择比较符")
	}
	if !driver.OperatorAllowed(kind, op) {
		return paramErr(fmt.Sprintf("该数据类型的比较符只能是：%s",
			strings.Join(driver.OperatorsForKind(kind), " / ")))
	}

	// 操作数校验（按算子）
	switch op {
	case driver.OpRange:
		// **必须两个槽位**（[下限, 上限]），空串表示该侧不检查。
		// 不允许只传一个：位置语义会让 ["40"] 被理解成"下限 40"，
		// 而填一个数的人多半是想说"上限 40" —— 与其猜，不如要求写清位置。
		if len(values) != 2 {
			return paramErr("区间比较符需要两个操作数（下限、上限），不检查的那侧留空")
		}
		var lo, hi *float64
		if len(values) > 0 && strings.TrimSpace(values[0]) != "" {
			v, err := strconv.ParseFloat(strings.TrimSpace(values[0]), 64)
			if err != nil {
				return paramErr("区间下限必须是数值")
			}
			lo = &v
		}
		if len(values) > 1 && strings.TrimSpace(values[1]) != "" {
			v, err := strconv.ParseFloat(strings.TrimSpace(values[1]), 64)
			if err != nil {
				return paramErr("区间上限必须是数值")
			}
			hi = &v
		}
		if lo == nil && hi == nil {
			return paramErr("区间比较符至少填下限或上限中的一个")
		}
		if lo != nil && hi != nil && *lo >= *hi {
			return paramErr("区间下限必须小于上限")
		}
		return nil

	case driver.OpGt, driver.OpGe, driver.OpLt, driver.OpLe:
		if _, err := singleNumberOperand(values, op); err != nil {
			return paramErr(err.Error())
		}
		return nil
	}

	// eq / ne / in 的语义按 Kind 分（数值比数值、布尔比真值、文本比字符串）
	if kind == driver.KindBool {
		if len(values) != 1 {
			return paramErr("布尔条件需要一个操作数（1 或 0）")
		}
		if !isBoolLiteral(values[0]) {
			return paramErr("布尔条件的操作数只能是 1、0、true 或 false")
		}
		return nil
	}
	if kind == driver.KindString {
		if op == driver.OpIn {
			if len(nonEmptyValues(values)) == 0 {
				return paramErr("集合比较符至少需要一个非空取值")
			}
			return nil
		}
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return paramErr("文本条件需要一个非空的比较值")
		}
		return nil
	}
	// 数值的 eq / ne
	if _, err := singleNumberOperand(values, op); err != nil {
		return paramErr(err.Error())
	}
	return nil
}

// singleNumberOperand 校验「恰好一个可解析为数值的操作数」，返回其错误（nil 表示通过）。
func singleNumberOperand(values []string, op string) (float64, error) {
	if len(values) != 1 {
		return 0, fmt.Errorf("比较符 %s 需要且只需要一个操作数", op)
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(values[0]), 64)
	if err != nil {
		return 0, fmt.Errorf("比较符 %s 的操作数必须是数值", op)
	}
	return v, nil
}

// isBoolLiteral 判断是否为可识别的布尔字面量（与 alarm 侧的归一化一致）。
func isBoolLiteral(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "0", "true", "false":
		return true
	}
	return false
}

// nonEmptyValues 去掉空白项后的操作数（保持原顺序）。
func nonEmptyValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// marshalThresholdValues 把操作数序列化成落库用的 JSON 数组字符串。
func marshalThresholdValues(values []string) string {
	clean := nonEmptyValues(values)
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return "" // []string 不会失败；真失败了退回空串（等价于未配置）
	}
	return string(raw)
}

// parseAddressTransforms 解析请求里的工程量变换原始 JSON。
// 空/省略/null 都表示未配置；数组交给 mappingdsl 做白名单与参数校验。
func parseAddressTransforms(raw json.RawMessage) ([]mappingdsl.Transform, error) {
	ts, err := mappingdsl.ParseNormalization(string(raw))
	if err != nil {
		return nil, appError.NewAppErrorCtx(enums.ParamValidEnum.GetCode(), err.Error(), enums.ParamValidEnum.GetMsgKey())
	}
	return ts, nil
}

// validateAddressTransforms 校验流水线与点位类型是否兼容。
//
// scale / round 只能配在数值点位上：配在 bool/string/time 上时采集侧每轮都会
// 报"不是数字"并保留原值，等于一个永不生效的配置。default 的回落值在数值点位
// 上也必须可解析为数值，否则同样每轮失败。
func validateAddressTransforms(ts []mappingdsl.Transform, kind string) error {
	if len(ts) == 0 {
		return nil
	}
	if mappingdsl.NormalizationForcesFloat(ts) && !driver.IsNumericKind(kind) {
		return appError.NewAppErrorCtx(enums.ParamValidEnum.GetCode(), "缩放/四舍五入变换仅适用于数值类型点位", enums.ParamValidEnum.GetMsgKey())
	}
	if driver.IsNumericKind(kind) {
		for _, t := range ts {
			if t.Op == mappingdsl.OpDefault {
				if _, ok := mappingdsl.ToFloat64(t.Value); !ok {
					return appError.NewAppErrorCtx(enums.ParamValidEnum.GetCode(), "数值点位的默认值必须可解析为数值", enums.ParamValidEnum.GetMsgKey())
				}
			}
		}
	}
	return nil
}

// marshalAddressTransforms 把流水线序列化为库里的 JSON；空流水线存空串（未配置）。
func marshalAddressTransforms(ts []mappingdsl.Transform) string {
	if len(ts) == 0 {
		return ""
	}
	raw, err := json.Marshal(ts)
	if err != nil {
		return ""
	}
	return string(raw)
}

// UpdateDeviceAddress 更新设备地址
func (s *DeviceAddressService) UpdateDeviceAddress(ctx context.Context, req *dto.UpdateDeviceAddressDTO) error {
	db := s.sqliteDB.WithContext(ctx)

	// 检查设备地址是否存在
	var existing po.DeviceAddress
	id := req.ID
	if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return appError.NewAppErrorCtx(enums.DeviceAddressNotExistsEnum.GetCode(), enums.DeviceAddressNotExistsEnum.GetMessage(), enums.DeviceAddressNotExistsEnum.GetMsgKey())
		}
		return err
	}

	// 检查名称是否被占用（修改名称时）
	if req.Name != "" && req.Name != existing.Name {
		var dup po.DeviceAddress
		if err := db.Where("device_id = ? AND name = ? AND id != ?", existing.DeviceID, req.Name, id).First(&dup).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if dup.ID != "" {
			return appError.NewAppErrorCtx(enums.DeviceAddressExistsEnum.GetCode(), enums.DeviceAddressExistsEnum.GetMessage(), enums.DeviceAddressExistsEnum.GetMsgKey())
		}
	}

	updates := make(map[string]interface{})
	if req.Name != "" {
		updates["name"] = req.Name
	}
	// label 为必填字段，binding 已保证非空，始终随更新写入
	updates["label"] = req.Label

	// 设备与协议名按需只查一次：类型/权限/绑定/阈值校验都要用。
	var device po.Device
	deviceLoaded := false
	loadDevice := func() error {
		if deviceLoaded {
			return nil
		}
		if err := db.Where("id = ?", existing.DeviceID).First(&device).Error; err != nil {
			return err
		}
		deviceLoaded = true
		return nil
	}

	effectiveInternal := existing.DataType
	if req.CommonDataType != "" || req.DataType != "" {
		if err := loadDevice(); err != nil {
			return err
		}
		common := req.CommonDataType
		if common == "" {
			// 兼容旧请求：dataType 视为通用类型名，映射后同步更新；
			// 无法映射时报错，不再直接存内部名（保证 data_type 恒为有效内部名）。
			common = req.DataType
		}
		internal, err := s.resolveDataType(s.getProtocolName(ctx, device.ProtocolID), common)
		if err != nil {
			return err
		}
		updates["common_data_type"] = common
		updates["data_type"] = internal
		effectiveInternal = internal
	}
	effectiveRW := existing.RwPermission
	if req.RwPermission != "" {
		updates["rw_permission"] = req.RwPermission
		effectiveRW = req.RwPermission
	}

	// 点位级布局三态：省略 = 不动；空串 = 清空覆写（回到跟随设备）；非空 = 覆写。
	// 表单始终整份提交，所以正常路径上指针不会是 nil。
	if req.ByteOrderLayout != nil {
		if err := loadDevice(); err != nil {
			return err
		}
		v, err := s.normalizeAddressLayout(*req.ByteOrderLayout,
			s.getProtocolName(ctx, device.ProtocolID), effectiveInternal)
		if err != nil {
			return err
		}
		updates["byte_order"] = v
	}

	// 物模型属性绑定是三态的：省略 = 不动，空串 = 解绑，非空 = 绑定。
	// 绑定或改变读写权限时，按更新后的生效值重新校验既有绑定；数据类型只是
	// 属性的说明，改点位类型不再影响绑定。
	rwChanged := req.RwPermission != ""
	typeChanged := req.CommonDataType != "" || req.DataType != ""
	if req.PropertyID != nil {
		newPropertyID := strings.TrimSpace(*req.PropertyID)
		if newPropertyID != "" {
			if err := s.validatePropertyBinding(ctx, newPropertyID, effectiveRW,
				newPropertyID == existing.PropertyID); err != nil {
				return err
			}
			// 只在换绑时检查：历史数据里的多绑行再保存其它字段不应被这条
			// 新规则挡住（否则用户被迫先处理一件与当前编辑无关的事）。
			if newPropertyID != existing.PropertyID {
				if err := ensurePropertySinglePoint(ctx, db, newPropertyID, existing.ID); err != nil {
					return err
				}
			}
		}
		updates["property_id"] = newPropertyID
	} else if existing.PropertyID != "" && rwChanged {
		if err := s.validatePropertyBinding(ctx, existing.PropertyID, effectiveRW, true); err != nil {
			return err
		}
	}
	// 采集组绑定三态：省略 = 不动，空串 = 解绑，非空 = 绑到该组。
	if req.GroupID != nil {
		newGroupID := strings.TrimSpace(*req.GroupID)
		if err := s.validateGroupBinding(ctx, db, existing.DeviceID, newGroupID); err != nil {
			return err
		}
		updates["group_id"] = newGroupID
	}
	if req.ScanFrequency > 0 {
		updates["scan_frequency"] = req.ScanFrequency
	}
	updates["description"] = req.Description
	if req.Status != nil {
		updates["status"] = *req.Status
	}

	// 报警条件：整个对象省略 = 不动（见 dto.DeviceAddressThresholdDTO）。传了就先校验再整份覆盖。
	thresholdInert := false
	if req.Threshold != nil {
		enabled, op, values := thresholdFields(req.Threshold)
		// Kind 按更新后的生效类型判断（effectiveInternal 已包含本次类型变更）。
		if err := loadDevice(); err != nil {
			return err
		}
		protocolName := s.getProtocolName(ctx, device.ProtocolID)
		if err := validateAddressThreshold(enabled, op, values, kindOfAddressType(protocolName, effectiveInternal)); err != nil {
			return err
		}
		stored := marshalThresholdValues(values)
		updates["threshold_enabled"] = boolToInt(enabled)
		updates["threshold_op"] = op
		updates["threshold_value"] = stored
		thresholdInert = !enabled || op == "" || stored == ""
	}

	// 工程量变换三态：省略 = 不动，[] = 清空，数组 = 整份替换。
	// 显式 null 与省略同义（部分 JSON 编码器会把"没有值"写成 null）。
	if req.Transform != nil && !bytes.Equal(bytes.TrimSpace(*req.Transform), []byte("null")) {
		transforms, err := parseAddressTransforms(*req.Transform)
		if err != nil {
			return err
		}
		if err := loadDevice(); err != nil {
			return err
		}
		kind := kindOfAddressType(s.getProtocolName(ctx, device.ProtocolID), effectiveInternal)
		if err := validateAddressTransforms(transforms, kind); err != nil {
			return err
		}
		updates["transform_json"] = marshalAddressTransforms(transforms)
	} else if existing.TransformJSON != "" && typeChanged {
		// 改了数据类型但没传新流水线：按新 Kind 复核库里那份，别把一个 scale
		// 留在已经变成 string/bool 的点位上 —— 那会让该点位每轮采集都走失败回退。
		transforms, err := parseAddressTransforms(json.RawMessage(existing.TransformJSON))
		if err != nil {
			return err
		}
		if err := loadDevice(); err != nil {
			return err
		}
		kind := kindOfAddressType(s.getProtocolName(ctx, device.ProtocolID), effectiveInternal)
		if err := validateAddressTransforms(transforms, kind); err != nil {
			return err
		}
	}

	if len(updates) == 0 {
		return nil
	}
	updates["updated_at"] = time.Now().Format("2006-01-02 15:04:05")

	if err := db.Model(&po.DeviceAddress{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return err
	}
	// 改成空配置后采集侧不再发任何信号（见 collector.PointThreshold.Inert），
	// 活跃超限报警若不显式清掉就永久挂在"未恢复"上。只清超限那一类 ——
	// 改阈值不该顺手清掉同一点位无关的采集质量报警。失败只记日志（收尾动作，不回滚配置）。
	if thresholdInert && s.alarmService != nil {
		if err := s.alarmService.ClearPointThresholdAlarm(ctx, id); err != nil {
			logger.Warn("deviceAddress: clear threshold alarm for address %s failed: %v", id, err)
		}
	}
	return nil
}

// DeleteDeviceAddress 删除设备地址。
// 删除后清除该点位的活跃质量报警（历史保留，尽力而为）——
// 点位没了就不会再有采集信号来恢复它，不清就会永久挂在"未恢复"上。
//
// 被事件触发规则引用（动作点位或条件点位）时**拒绝删除**（见
// ensureAddressesNotReferencedByTriggerRules）：删掉后规则会持续报点位不存在，
// 条件点位也再不会产生样本。
func (s *DeviceAddressService) DeleteDeviceAddress(ctx context.Context, id string) error {
	err := s.sqliteDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing po.DeviceAddress
		if err := tx.Select("id").Where("id = ?", id).First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return appError.NewAppErrorCtx(enums.DeviceAddressNotExistsEnum.GetCode(), enums.DeviceAddressNotExistsEnum.GetMessage(), enums.DeviceAddressNotExistsEnum.GetMsgKey())
			}
			return err
		}
		if err := ensureAddressesNotReferencedByTriggerRules(tx, []string{id}); err != nil {
			return err
		}
		if err := ensureAddressesNotReferencedByFlows(tx, []string{id}); err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&po.DeviceAddress{}).Error
	})
	if err != nil {
		return err
	}
	s.clearPointAlarms(ctx, []string{id})
	return nil
}

// BatchDeleteDeviceAddress 批量删除设备地址，返回实际删除的行数。
//
// 一条语句删完，而不是循环调用 DeleteDeviceAddress：单条删除在 id 不存在时会报错
// 并回滚，而批量场景下"某个地址刚被别人删掉"是常态，用它会让**整批都删不掉**。
// 所以这里不做逐条存在性校验，也不因个别 id 缺失而失败 —— 删了多少就说多少，
// 由调用方决定怎么提示（见 vo.BatchDeleteAddressResultVO）。
//
// device_id 参与 WHERE：只删这台设备名下的地址，见 BatchDeleteDeviceAddressDTO 的说明。
// 删除后同样清除这些点位的活跃质量报警（与单条删除一致）。
//
// 被事件触发规则引用时整批拒绝（与设备批量删除同口径）：只检查**这次真会删掉**的
// 点位 —— 传进来但不属于该设备的 id 不参与引用检查，否则会凭空拦下一次合法删除。
func (s *DeviceAddressService) BatchDeleteDeviceAddress(ctx context.Context, deviceID string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	err := s.sqliteDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var targets []po.DeviceAddress
		if err := tx.Select("id").Where("device_id = ? AND id IN ?", deviceID, ids).
			Find(&targets).Error; err != nil {
			return err
		}
		targetIDs := make([]string, 0, len(targets))
		for _, a := range targets {
			targetIDs = append(targetIDs, a.ID)
		}
		if err := ensureAddressesNotReferencedByTriggerRules(tx, targetIDs); err != nil {
			return err
		}
		if err := ensureAddressesNotReferencedByFlows(tx, targetIDs); err != nil {
			return err
		}
		result := tx.Where("device_id = ? AND id IN ?", deviceID, ids).Delete(&po.DeviceAddress{})
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.clearPointAlarms(ctx, ids)
	return deleted, nil
}

// clearPointAlarms 清除一批点位的活跃质量报警（历史保留，尽力而为）。
// 失败只记日志：清理是删除操作的收尾，不该让它把"点位已删掉"这个既成事实回滚。
func (s *DeviceAddressService) clearPointAlarms(ctx context.Context, ids []string) {
	if s.alarmService == nil {
		return
	}
	for _, id := range ids {
		if err := s.alarmService.ClearPointAlarm(ctx, id); err != nil {
			logger.Warn("deviceAddress: clear quality alarm for deleted address %s failed: %v", id, err)
		}
	}
}

// BatchAssignCollectorGroup 批量把点位分配/解绑到采集组，返回实际更新行数。
//
// device_id 参与 WHERE：只更新这台设备名下的点位。groupID 为空 = 解绑，
// 非空时先校验组属于该设备（防止把 A 设备的点位绑到 B 设备的组）。
// 个别 id 不存在/不属于该设备时跳过，不因部分失败回滚整批（与批量删除语义一致）。
func (s *DeviceAddressService) BatchAssignCollectorGroup(ctx context.Context, deviceID, groupID string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	groupID = strings.TrimSpace(groupID)
	var assigned int64
	err := s.sqliteDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.validateGroupBinding(ctx, tx, deviceID, groupID); err != nil {
			return err
		}
		result := tx.Model(&po.DeviceAddress{}).
			Where("device_id = ? AND id IN ?", deviceID, ids).
			Updates(map[string]interface{}{
				"group_id":   groupID,
				"updated_at": time.Now().Format("2006-01-02 15:04:05"),
			})
		if result.Error != nil {
			return result.Error
		}
		assigned = result.RowsAffected
		return nil
	})
	if err != nil {
		return 0, err
	}
	return assigned, nil
}

// validateGroupBinding 校验 groupID 属于 deviceID。空 groupID 表示不分组，直接通过。
func (s *DeviceAddressService) validateGroupBinding(ctx context.Context, db *gorm.DB, deviceID, groupID string) error {
	if groupID == "" {
		return nil
	}
	var group po.CollectorGroup
	if err := db.WithContext(ctx).Where("id = ?", groupID).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return appError.NewAppErrorCtx(enums.CollectorGroupDeviceMismatchEnum.GetCode(),
				enums.CollectorGroupDeviceMismatchEnum.GetMessage(), enums.CollectorGroupDeviceMismatchEnum.GetMsgKey())
		}
		return err
	}
	if group.DeviceID != deviceID {
		return appError.NewAppErrorCtx(enums.CollectorGroupDeviceMismatchEnum.GetCode(),
			enums.CollectorGroupDeviceMismatchEnum.GetMessage(), enums.CollectorGroupDeviceMismatchEnum.GetMsgKey())
	}
	return nil
}

// GetDeviceAddressByID 根据ID查询设备地址
func (s *DeviceAddressService) GetDeviceAddressByID(ctx context.Context, id string) (*vo.DeviceAddressVO, error) {
	var addr po.DeviceAddress
	if err := s.sqliteDB.WithContext(ctx).Where("id = ?", id).First(&addr).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, appError.NewAppErrorCtx(enums.DeviceAddressNotExistsEnum.GetCode(), enums.DeviceAddressNotExistsEnum.GetMessage(), enums.DeviceAddressNotExistsEnum.GetMsgKey())
		}
		return nil, err
	}

	records := []vo.DeviceAddressVO{addressVO(addr)}
	if err := s.enrichAddressVOs(ctx, records); err != nil {
		return nil, err
	}
	return &records[0], nil
}

// PageDeviceAddress 设备地址分页查询（支持设备ID过滤 + 名称模糊检索）
func (s *DeviceAddressService) PageDeviceAddress(ctx context.Context, req *dto.PageDeviceAddressDTO) (*response.PageVo[vo.DeviceAddressVO], error) {
	db := s.sqliteDB.WithContext(ctx).Model(&po.DeviceAddress{})

	if req.DeviceID != "" {
		db = db.Where("device_id = ?", req.DeviceID)
	}
	if req.Name != "" {
		db = db.Where("name LIKE ?", "%"+req.Name+"%")
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}

	var addrs []po.DeviceAddress
	offset := (req.Page - 1) * req.Size
	// 与实时监控页同一顺序（新增在前）。排序必须带 id 兜底：created_at 只精确到
	// 秒，点扫/批量导入常在同一秒写入多行，只按 created_at 排序时翻页会重复或漏行。
	if err := db.Offset(offset).Limit(req.Size).
		Order("created_at DESC, id DESC").Find(&addrs).Error; err != nil {
		return nil, err
	}

	records := make([]vo.DeviceAddressVO, len(addrs))
	for i, a := range addrs {
		records[i] = addressVO(a)
	}
	if err := s.enrichAddressVOs(ctx, records); err != nil {
		return nil, err
	}

	return &response.PageVo[vo.DeviceAddressVO]{
		Page:    req.Page,
		Size:    req.Size,
		Total:   total,
		Records: records,
	}, nil
}

// GetAddressesByIDs 根据设备ID数组 + 点位ID数组批量查询点位（仅取 id/device_id/label/property_id 四列）。
// deviceIDs 作归属过滤：不属于这些设备的点位视为不存在。库中不存在的ID不出现在结果里；
// 任一列表为空直接返回空切片，不访问数据库。
func (s *DeviceAddressService) GetAddressesByIDs(ctx context.Context, deviceIDs, addressIDs []string) ([]po.DeviceAddress, error) {
	if len(deviceIDs) == 0 || len(addressIDs) == 0 {
		return nil, nil
	}
	var addrs []po.DeviceAddress
	if err := s.sqliteDB.WithContext(ctx).Select("id", "device_id", "label", "property_id").
		Where("device_id IN ? AND id IN ?", deviceIDs, addressIDs).Find(&addrs).Error; err != nil {
		return nil, err
	}
	return addrs, nil
}

// ListAddressesByDeviceIDs 批量取这批设备名下的全部点位（供开放接口分批同步一次查完）。
//
// 一条 `device_id IN (…)` 查完，走已有的 idx_device_address_device_name
// （device_id 是前导列）；**不逐台设备查**，否则同步一台设备多一次查询。
// deviceIDs 为空直接返回 nil 且不访问数据库（照 GetAddressesByIDs 的先例）。
// 返回顺序按 (device_id, id)，由调用方自行分组。
func (s *DeviceAddressService) ListAddressesByDeviceIDs(ctx context.Context, deviceIDs []string) ([]vo.DeviceAddressVO, error) {
	if len(deviceIDs) == 0 {
		return nil, nil
	}
	var addrs []po.DeviceAddress
	if err := s.sqliteDB.WithContext(ctx).
		Where("device_id IN ?", deviceIDs).
		Order("device_id ASC, id ASC").Find(&addrs).Error; err != nil {
		return nil, err
	}
	records := make([]vo.DeviceAddressVO, len(addrs))
	for i, a := range addrs {
		records[i] = addressVO(a)
	}
	if err := s.enrichAddressVOs(ctx, records); err != nil {
		return nil, err
	}
	return records, nil
}

// addressVO 把点位行映射为 VO。三处查询出口（单条 / 4.4 分页 / 4.5 同步）共用，
// 避免字段增减时只改到其中一处。对外 VO 会在 OpenApiService 里进一步剔除阈值等内部列。
func addressVO(a po.DeviceAddress) vo.DeviceAddressVO {
	return vo.DeviceAddressVO{
		ID:               a.ID,
		DeviceID:         a.DeviceID,
		PropertyID:       a.PropertyID,
		Name:             a.Name,
		Label:            a.Label,
		CommonDataType:   a.CommonDataType,
		DataType:         a.DataType,
		ByteOrderLayout:  a.ByteOrderLayout,
		RwPermission:     a.RwPermission,
		GroupID:          a.GroupID,
		ScanFrequency:    a.ScanFrequency,
		Description:      a.Description,
		Status:           a.Status,
		ThresholdEnabled: a.ThresholdEnabled,
		ThresholdOp:      a.ThresholdOp,
		ThresholdValue:   a.ThresholdValue,
		TransformJSON:    a.TransformJSON,
		CreatedAt:        a.CreatedAt,
		UpdatedAt:        a.UpdatedAt,
	}
}

// enrichAddressVOs 为由 DB 行直接映射的点位 VO 补齐展示用冗余字段（物模型属性 + 采集组）。
func (s *DeviceAddressService) enrichAddressVOs(ctx context.Context, records []vo.DeviceAddressVO) error {
	if err := s.fillAddressProperty(ctx, records); err != nil {
		return err
	}

	// 采集组展示字段：按 groupId 批量补全，避免每行再查一次。
	groupIDs := make([]string, 0, len(records))
	seenGroup := make(map[string]struct{}, len(records))
	for _, r := range records {
		if r.GroupID == "" {
			continue
		}
		if _, ok := seenGroup[r.GroupID]; ok {
			continue
		}
		seenGroup[r.GroupID] = struct{}{}
		groupIDs = append(groupIDs, r.GroupID)
	}
	if len(groupIDs) == 0 {
		return nil
	}

	var groups []po.CollectorGroup
	if err := s.sqliteDB.WithContext(ctx).Select("id", "name", "interval_ms", "status").
		Where("id IN ?", groupIDs).Find(&groups).Error; err != nil {
		return err
	}
	groupByID := make(map[string]po.CollectorGroup, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
	}
	for i := range records {
		if g, ok := groupByID[records[i].GroupID]; ok {
			records[i].GroupName = g.Name
			records[i].GroupIntervalMs = g.IntervalMs
			records[i].GroupStatus = g.Status
		}
	}
	return nil
}

// fillAddressProperty 按 PropertyID 批量补全属性的 identifier/name/accessMode 与所属物模型名（展示用）。
// 查不到时留空：属性删除有绑定守卫，正常不会出现悬空 id，这里不把它升级成错误。
//
// 单列出来是因为开放接口的批量点位标签（4.3）只要这组字段，不需要采集组补全。
func (s *DeviceAddressService) fillAddressProperty(ctx context.Context, records []vo.DeviceAddressVO) error {
	ids := make([]string, 0, len(records))
	seen := make(map[string]struct{}, len(records))
	for _, r := range records {
		if r.PropertyID == "" {
			continue
		}
		if _, ok := seen[r.PropertyID]; ok {
			continue
		}
		seen[r.PropertyID] = struct{}{}
		ids = append(ids, r.PropertyID)
	}
	if len(ids) == 0 {
		return nil
	}

	var props []po.ThingModelProperty
	if err := s.sqliteDB.WithContext(ctx).Select("id", "model_id", "identifier", "name", "access_mode").
		Where("id IN ?", ids).Find(&props).Error; err != nil {
		return err
	}
	byID := make(map[string]po.ThingModelProperty, len(props))
	modelIDs := make([]string, 0, len(props))
	seenModel := make(map[string]struct{}, len(props))
	for _, p := range props {
		byID[p.ID] = p
		if p.ModelID == "" {
			continue
		}
		if _, ok := seenModel[p.ModelID]; ok {
			continue
		}
		seenModel[p.ModelID] = struct{}{}
		modelIDs = append(modelIDs, p.ModelID)
	}
	// 模型名同样是展示冗余，一次请求涉及的模型数很小，仍按 IN 批量查。
	modelNames := make(map[string]string, len(modelIDs))
	if len(modelIDs) > 0 {
		var models []po.ThingModel
		if err := s.sqliteDB.WithContext(ctx).Select("id", "name").
			Where("id IN ?", modelIDs).Find(&models).Error; err != nil {
			return err
		}
		for _, m := range models {
			modelNames[m.ID] = m.Name
		}
	}
	for i := range records {
		if p, ok := byID[records[i].PropertyID]; ok {
			records[i].PropertyIdentifier = p.Identifier
			records[i].PropertyName = p.Name
			records[i].PropertyAccessMode = p.AccessMode
			records[i].PropertyModelID = p.ModelID
			records[i].PropertyModelName = modelNames[p.ModelID]
		}
	}
	return nil
}

// getProtocolName 根据协议 ID 查询协议名称（iot_protocol.name），
// 协议不存在或查询失败时返回空串。
func (s *DeviceAddressService) getProtocolName(ctx context.Context, protocolID string) string {
	if protocolID == "" {
		return ""
	}
	var protocol po.IotProtocol
	if err := s.sqliteDB.WithContext(ctx).Where("id = ?", protocolID).First(&protocol).Error; err != nil {
		return ""
	}
	return protocol.Name
}

// resolveDataType 根据设备所属协议，将通用数据类型名映射为协议内部类型名。
// 协议不存在或该协议不支持该通用类型时返回错误。
func (s *DeviceAddressService) resolveDataType(protocolName, commonType string) (string, error) {
	internal, ok := driver.LookupDataType(protocolName, commonType)
	if !ok {
		return "", appError.NewAppErrorCtx(enums.DeviceAddressDataTypeErrEnum.GetCode(), enums.DeviceAddressDataTypeErrEnum.GetMessage(), enums.DeviceAddressDataTypeErrEnum.GetMsgKey())
	}
	return internal, nil
}

// ==================== Excel 批量导入设备地址 ====================

// 设备地址导入模板的枚举与可读名。
//
// 模板由后端生成，拿不到前端 i18n；读写权限的中文名与
// 前端 deviceAddress 的读写权限文案保持一致，改一处须同步另一处。
var (
	deviceAddressRWPermissionCodes        = []string{"R", "W", "RW"}
	deviceAddressRWPermissionDisplayNames = map[string]string{
		"R": "只读", "W": "只写", "RW": "读写",
	}
	// 通用数据类型（driver.CommonDataTypes）的中文名。协议扩展类型没有通用
	// 中文名，模板里直接显示 code（见 constants.BuildEnumOptions）。
	commonDataTypeDisplayNames = map[string]string{
		driver.TypeBoolean: "布尔",
		driver.TypeDate:    "日期",
		driver.TypeString:  "字符串",
		driver.TypeByte:    "字节",
		driver.TypeChar:    "字符",
		driver.TypeShort:   "短整型",
		driver.TypeWord:    "字",
		driver.TypeDWord:   "双字",
		driver.TypeLong:    "长整型",
		driver.TypeFloat:   "单精度浮点",
		driver.TypeDouble:  "双精度浮点",
		driver.TypeBCD:     "BCD 码",
		driver.TypeLBCD:    "LBCD 码",
	}

	// 扫描频率没有固定枚举，模板用「常用值下拉 + 允许手工输入」：
	// 括号里的秒数给人看，导入时取开头数字，纯数字写法照常可用。
	deviceAddressScanFrequencyOptions = []string{
		"200（0.2 秒）",
		"500（0.5 秒）",
		"1000（1 秒，默认）",
		"2000（2 秒）",
		"5000（5 秒）",
		"10000（10 秒）",
		"30000（30 秒）",
		"60000（1 分钟）",
	}

	scanFrequencyPattern = regexp.MustCompile(`^(-?\d+)\s*(?:[（(].*[）)])?$`)
)

// parseScanFrequency 解析扫描频率单元格：`500` 与 `500（0.5 秒）` 都接受。
func parseScanFrequency(raw string) (int, bool) {
	m := scanFrequencyPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, false
	}
	freq, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return freq, true
}

// deviceAddressTypeCodes 某协议可用于点位配置的通用类型名（common + extended）。
// 插件尚未加载时 AvailableTypes 返回空，回退到内置 CommonDataTypes，
// 否则模板会得到一列空下拉。
func deviceAddressTypeCodes(protocolName string) []string {
	common, extended := driver.AvailableTypes(driver.ScopeOf(protocolName))
	out := append(append([]string(nil), common...), extended...)
	if len(out) == 0 {
		out = append(out, driver.CommonDataTypes...)
	}
	return out
}

// ImportDeviceAddresses 从 Excel(.xlsx) 批量导入指定设备下的地址点位。
// 模板七列：名称 / 标签 / 通用数据类型 / 读写权限 / 扫描频率 / 描述 / 字节序布局。
// 前六列是历史模板的完整表头，**保持前缀校验**，因此旧的六列文件仍可直接导入；
// 第七列「字节序布局」省略时按跟随设备处理。
// 按当前设备的协议将通用数据类型映射为协议内部类型；字段不合法或协议不支持该类型时跳过该行，
// 名称重复（库内或文件内）跳过该行；其余行部分导入并返回汇总，供前端展示失败明细。
func (s *DeviceAddressService) ImportDeviceAddresses(ctx context.Context, deviceID string, data []byte) (*vo.ExcelImportResultVO, error) {
	// 设备必须存在（决定协议与数据类型映射）
	var device po.Device
	if err := s.sqliteDB.WithContext(ctx).Where("id = ?", deviceID).First(&device).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, appError.NewAppErrorCtx(enums.DeviceNotExistsEnum.GetCode(), enums.DeviceNotExistsEnum.GetMessage(), enums.DeviceNotExistsEnum.GetMsgKey())
		}
		return nil, err
	}
	protocolName := s.getProtocolName(ctx, device.ProtocolID)
	typeCodes := deviceAddressTypeCodes(protocolName)

	// 预加载该设备已有地址名，用于去重
	var names []string
	if err := s.sqliteDB.WithContext(ctx).Model(&po.DeviceAddress{}).Where("device_id = ?", deviceID).Pluck("name", &names).Error; err != nil {
		return nil, err
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	return excelutil.Import(ctx, s.sqliteDB, data, excelutil.Options[po.DeviceAddress]{
		// 表头只校验前 6 列：新模板多了第七列「字节序布局」，但旧文件必须继续可导入。
		Headers:      []string{"名称", "标签", "通用数据类型", "读写权限", "扫描频率", "描述"},
		ExistingKeys: names,
		Cols:         7,
		DupMsg:       enums.DeviceAddressExistsEnum.GetMessage(),
		Parse: func(row []string) (*po.DeviceAddress, string, string) {
			name := excelutil.Cell(row, 0)
			label := excelutil.Cell(row, 1)
			commonTypeRaw := excelutil.Cell(row, 2)
			rwRaw := excelutil.Cell(row, 3)
			scanFreq := excelutil.Cell(row, 4)
			desc := excelutil.Cell(row, 5)
			layoutRaw := excelutil.Cell(row, 6) // 第七列可省略（旧模板）：空串 = 跟随设备
			reason, frequency := validateAddressImportRow(name, label, commonTypeRaw, rwRaw, scanFreq)
			if reason != "" {
				return nil, name, reason
			}

			// 数据类型接受模板下拉项「单精度浮点（Float）」、中文名或 code。
			// 无法识别时保留原值，交给 LookupDataType 报「协议不支持」，与旧的
			// 纯 code 写法保持同一类错误。
			commonType := strings.TrimSpace(commonTypeRaw)
			if code, ok := constants.ParseEnumValue(commonTypeRaw, typeCodes, commonDataTypeDisplayNames); ok {
				commonType = code
			}
			// 读写权限同样接受「只读（R）」/「只读」/「R」三种写法。
			rwPermission, ok := constants.ParseEnumValue(rwRaw, deviceAddressRWPermissionCodes, deviceAddressRWPermissionDisplayNames)
			if !ok {
				return nil, name, "读写权限须为 R/W/RW（或 只读/只写/读写）"
			}

			// 通用数据类型 → 协议内部类型（与单条创建走同一套映射）
			internal, ok := driver.LookupDataType(protocolName, commonType)
			if !ok {
				return nil, name, fmt.Sprintf("协议不支持该数据类型：%s", commonType)
			}
			// 布局必须在类型解析之后校验：可选集合由值宽度与协议能力共同决定。
			layout, layoutReason := resolveAddressLayoutForScope(layoutRaw, driver.ScopeOf(protocolName), protocolName,
				addressTypeSize(protocolName, internal))
			if layoutReason != "" {
				return nil, name, layoutReason
			}
			return &po.DeviceAddress{
				DeviceID:        deviceID,
				Name:            name,
				Label:           label,
				CommonDataType:  commonType,
				DataType:        internal,
				ByteOrderLayout: layout,
				RwPermission:    rwPermission,
				ScanFrequency:   frequency,
				Description:     desc,
				Status:          1,
				CreatedAt:       now,
				UpdatedAt:       now,
			}, name, ""
		},
	})
}

// validateAddressImportRow 校验单行地址导入数据（纯函数，便于单测；去重由 excelutil.Import 统一处理）。
// 返回 (失败原因, 扫描频率)；reason 为 "" 表示通过，frequency 为解析后的扫描频率
// （空/缺省或 <=0 时按默认 1000 处理，与单条创建逻辑一致）。
func validateAddressImportRow(name, label, commonType, rwPermission, scanFreq string) (string, int) {
	if name == "" {
		return "名称为空", 0
	}
	if utf8.RuneCountInString(name) > 100 {
		return "名称不能超过100个字符", 0
	}
	if label == "" {
		return "标签为空", 0
	}
	if utf8.RuneCountInString(label) > 100 {
		return "标签不能超过100个字符", 0
	}
	if commonType == "" {
		return "通用数据类型为空", 0
	}
	if _, ok := constants.ParseEnumValue(rwPermission, deviceAddressRWPermissionCodes, deviceAddressRWPermissionDisplayNames); !ok {
		return "读写权限须为 R/W/RW（或 只读/只写/读写）", 0
	}
	if scanFreq == "" {
		return "", 1000
	}
	freq, ok := parseScanFrequency(scanFreq)
	if !ok {
		return "扫描频率格式不正确（填毫秒整数，或从下拉选择）", 0
	}
	if freq <= 0 {
		return "", 1000
	}
	return "", freq
}

// GenerateDeviceAddressImportTemplate 生成设备地址导入模板（.xlsx）：
// 表头「名称/标签/通用数据类型/读写权限/扫描频率/描述/字节序布局」+ 示例行 + 冻结首行。
// 「字节序布局」的可选集合随设备协议变化，省略或「跟随设备」表示沿用设备配置。
//
// deviceID 非空时按该设备的协议给出数据类型下拉（common + 扩展类型）与布局
// 下拉；协议不支持点位级布局时，布局列只留「跟随设备」，避免模板引导用户
// 填一个保存时必然被拒的值。deviceID 为空（通用模板）时保留完整布局集合。
// 读写权限是固定枚举，始终严格下拉。
func (s *DeviceAddressService) GenerateDeviceAddressImportTemplate(ctx context.Context, deviceID string) (*bytes.Buffer, error) {
	typeCodes := []string(nil)
	typesComplete := false
	protocolName := ""
	if deviceID = strings.TrimSpace(deviceID); deviceID != "" {
		var device po.Device
		if err := s.sqliteDB.WithContext(ctx).Where("id = ?", deviceID).First(&device).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, appError.NewAppErrorCtx(enums.DeviceNotExistsEnum.GetCode(), enums.DeviceNotExistsEnum.GetMessage(), enums.DeviceNotExistsEnum.GetMsgKey())
			}
			return nil, err
		}
		protocolName = s.getProtocolName(ctx, device.ProtocolID)
		common, extended := driver.AvailableTypes(driver.ScopeOf(protocolName))
		typeCodes = append(append([]string(nil), common...), extended...)
		typesComplete = len(typeCodes) > 0
	}
	if len(typeCodes) == 0 {
		typeCodes = append(typeCodes, driver.CommonDataTypes...)
	}

	layoutOptions := []string{"跟随设备"}
	layoutPrompt := "排列布局按数据类型的值宽度选择：16 位 ABCD/BADC，32 位 ABCD/CDAB/BADC/DCBA，64 位为带 8 个字母的名字。不确定时保持「跟随设备」"
	if protocolName == "" {
		layoutOptions = append(layoutOptions, addressLayoutOptions...)
	} else if sizes, ok := layoutCapableScopes[strings.ToLower(driver.ScopeOf(protocolName))]; ok {
		layoutOptions = append(layoutOptions, addressLayoutOptions...)
		if !sizes[0] {
			layoutPrompt += "；该协议的字符串点位不支持点位级布局，只能跟随设备"
		}
	} else {
		layoutPrompt = fmt.Sprintf("协议 %s 不支持点位级布局，布局列只能保持「跟随设备」", protocolName)
	}

	return excelutil.BuildTemplateWithLists(
		[]string{"名称", "标签", "通用数据类型", "读写权限", "扫描频率", "描述", "字节序布局"},
		[]string{"D0", "车间温度", "单精度浮点（Float）", "只读（R）", "1000（1 秒，默认）", "示例数据，可删除或覆盖", "跟随设备"},
		[]float64{24, 24, 22, 16, 18, 36, 16},
		[]excelutil.ListValidation{
			{
				Col:         2,
				Options:     constants.BuildEnumOptions(typeCodes, commonDataTypeDisplayNames),
				Prompt:      "请选择该协议支持的数据类型；扩展类型可手工填写",
				AllowCustom: !typesComplete,
			},
			{
				Col:     3,
				Options: constants.BuildEnumOptions(deviceAddressRWPermissionCodes, deviceAddressRWPermissionDisplayNames),
				Prompt:  "请选择读写权限",
			},
			{
				Col:         4,
				Options:     deviceAddressScanFrequencyOptions,
				Prompt:      "请选择常用扫描频率（毫秒），也可直接输入正整数",
				AllowCustom: true,
			},
			{
				Col:     6,
				Options: layoutOptions,
				Prompt:  layoutPrompt,
			},
		},
	)
}
