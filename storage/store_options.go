package storage

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"server/pb"
)

const (
	// OptionKeyImageQuality 是客户端 CONST.SETTING_TYPE.IMAGEQUALITY（画质档位）：
	// CheckValidTable 仅接受 "1"（低）、"2"（中）、"3"（高）；非法值（如历史默认 "0.8"）
	// 不得下发，交由客户端按设备内存默认选档。
	OptionKeyImageQuality int32 = 1002

	// OptionKeyRendererEnhance 是客户端 CONST.SETTING_TYPE.RENDERER_ENHANCE（渲染增强）：
	// CheckValidTable 仅接受 "0"（关）与 "1"（开）；未设置或非法值（如历史默认 "0.8"）
	// 归一为 "1"（开），玩家显式保存的 "0" 原样保留。
	OptionKeyRendererEnhance          int32 = 1003
	DefaultRendererEnhanceOptionValue       = "1"

	// OptionKeyFPS 是客户端 CONST.SETTING_TYPE.FPS（mt.lua:507）：
	// CheckValidTable 仅接受 "1"（30 帧）与 "2"（60 帧）；非法值（如旧默认 "0"）
	// 会被客户端 _RefreshOption 回落为 DefaultValue="1"（30 帧）并覆写 PlayerPrefs。
	OptionKeyFPS          int32 = 1005
	DefaultFPSOptionValue       = "2"

	// OptionKeyHDR 是客户端 CONST.SETTING_TYPE.HDR（HDR 高动态范围）：
	// CheckValidTable 仅接受 "0"（关）与 "1"（开）；未设置或非法值默认归一为 "1"（开），
	// 玩家显式保存的 "0" 原样保留。
	OptionKeyHDR          int32 = 1008
	DefaultHDROptionValue       = "1"
)

func normalizeFPSOptionValue(v string) string {
	if v == "1" || v == "2" {
		return v
	}
	return DefaultFPSOptionValue
}

// normalizePlayerOptionValue 对画质/渲染/帧率/HDR 选项执行读写统一的幂等归一。
// 返回值 keep=false 表示该键为非法值且无固定服务端默认值，调用方应跳过下发或不持久化。
func normalizePlayerOptionValue(key int32, v string) (string, bool) {
	switch key {
	case OptionKeyImageQuality:
		if v == "1" || v == "2" || v == "3" {
			return v, true
		}
		return "", false
	case OptionKeyRendererEnhance:
		if v == "0" || v == "1" {
			return v, true
		}
		return DefaultRendererEnhanceOptionValue, true
	case OptionKeyFPS:
		return normalizeFPSOptionValue(v), true
	case OptionKeyHDR:
		if v == "0" || v == "1" {
			return v, true
		}
		return DefaultHDROptionValue, true
	default:
		return v, true
	}
}

// SetPlayerOptions updates player game options
func (s *Store) SetPlayerOptions(uid int32, opts []*pb.Option) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.players[uid]
	if !ok || p == nil {
		return fmt.Errorf("player %d not found", uid)
	}
	if p.Options == nil {
		p.Options = make(map[int32]string)
	}
	for _, opt := range opts {
		if opt != nil && opt.Key != nil && opt.Value != nil {
			// Defensive copy of the string: the request object may be reused or
			// mutated by the caller after this returns, and Options is persisted
			// long-term. Copying decouples the stored value from the wire buffer.
			key := *opt.Key
			val := strings.Clone(*opt.Value)
			norm, keep := normalizePlayerOptionValue(key, val)
			if !keep {
				delete(p.Options, key)
				continue
			}
			p.Options[key] = norm
		}
	}
	p.UpdatedAt = time.Now().Unix()
	s.savePlayerLocked(uid)
	return nil
}

// GetPlayerOptions returns player options, with default fallbacks
func (s *Store) GetPlayerOptions(uid int32) []*pb.Option {
	s.mu.RLock()
	defer s.mu.RUnlock()

	defaults := map[int32]string{
		1001:                     "0.8",
		OptionKeyRendererEnhance: DefaultRendererEnhanceOptionValue,
		// 1004 是客户端 CONST.SETTING_TYPE.COMBAT_ANIM（战斗动画）。原默认 "0"
		// （关）会让新号进战斗全程无动画；主人裁决默认开，统一为 "1"。
		1004:         "1",
		OptionKeyFPS: DefaultFPSOptionValue,
		1006:         "0",
		1007:         "0",
		OptionKeyHDR: DefaultHDROptionValue,
	}

	p, ok := s.players[uid]
	if ok && p != nil && len(p.Options) > 0 {
		for k, v := range p.Options {
			// 读路径仅在输出副本中执行幂等归一，不回写存档。
			norm, keep := normalizePlayerOptionValue(k, v)
			if !keep {
				delete(defaults, k)
				continue
			}
			defaults[k] = norm
		}
	}

	// Emit keys in ascending order instead of raw map iteration order. The
	// SetOption contents never depend on order, but a stable order makes the
	// login payload byte-for-byte reproducible across calls (easier to diff,
	// sign-verify and test) and avoids spurious "option list changed" noise.
	keys := make([]int32, 0, len(defaults))
	for k := range defaults {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	res := make([]*pb.Option, 0, len(keys))
	for _, k := range keys {
		key := k
		val := defaults[k]
		res = append(res, &pb.Option{
			Key:   &key,
			Value: &val,
		})
	}
	return res
}
