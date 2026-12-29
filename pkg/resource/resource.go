package resource

import (
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type Summary struct {
	TotalRequests     map[string]resource.Quantity
	TotalLimits       map[string]resource.Quantity
	InitMaxRequests   map[string]resource.Quantity
	InitMaxLimits     map[string]resource.Quantity
	EffectiveRequests map[string]resource.Quantity
	EffectiveLimits   map[string]resource.Quantity
}

func NewSummary() *Summary {
	return &Summary{
		TotalRequests:     make(map[string]resource.Quantity),
		TotalLimits:       make(map[string]resource.Quantity),
		InitMaxRequests:   make(map[string]resource.Quantity),
		InitMaxLimits:     make(map[string]resource.Quantity),
		EffectiveRequests: make(map[string]resource.Quantity),
		EffectiveLimits:   make(map[string]resource.Quantity),
	}
}

func Aggregate(podSpec map[string]interface{}) (*Summary, error) {
	s := NewSummary()

	if err := processContainers(podSpec, "initContainers", s, true); err != nil {
		return nil, err
	}

	if err := processContainers(podSpec, "containers", s, false); err != nil {
		return nil, err
	}

	calculateEffective(s)
	return s, nil
}

func processContainers(podSpec map[string]interface{}, field string, s *Summary, isInit bool) error {
	containers, found, err := unstructured.NestedSlice(podSpec, field)
	if err != nil {
		return fmt.Errorf("%s取得エラー: %w", field, err)
	}
	if !found {
		return nil
	}

	for i, c := range containers {
		container, ok := c.(map[string]interface{})
		if !ok {
			continue
		}

		name, _ := container["name"].(string)
		if name == "" {
			name = fmt.Sprintf("%s[%d]", field, i)
		}

		rawRes, exists := container["resources"]
		if !exists || rawRes == nil {
			continue
		}

		res, ok := rawRes.(map[string]interface{})
		if !ok {
			return fmt.Errorf("container %q: resources must be a map", name)
		}

		if err := processResource(name, res, "requests", s, isInit, updateMax, sumValues); err != nil {
			return err
		}
		if err := processResource(name, res, "limits", s, isInit, updateMax, sumValues); err != nil {
			return err
		}
	}
	return nil
}

func processResource(containerName string, res map[string]interface{}, rt string, s *Summary, isInit bool,
	initFn func(dest, src map[string]resource.Quantity),
	mainFn func(dest, src map[string]resource.Quantity),
) error {
	raw, exists := res[rt]
	if !exists || raw == nil {
		return nil
	}

	resources, ok := raw.(map[string]interface{})
	if !ok {
		return fmt.Errorf("container %q: %s must be a map", containerName, rt)
	}

	qtyMap := make(map[string]resource.Quantity, len(resources))

	for k, v := range resources {
		valStr := fmt.Sprintf("%v", v)
		qty, err := resource.ParseQuantity(valStr)
		if err != nil {
			return fmt.Errorf("container %q: invalid %s.%s quantity %q: %w", containerName, rt, k, valStr, err)
		}
		qtyMap[k] = qty
	}

	if isInit {
		initFn(getTargetMap(rt, s, true), qtyMap)
	} else {
		mainFn(getTargetMap(rt, s, false), qtyMap)
	}
	return nil
}

func getTargetMap(rt string, s *Summary, isInit bool) map[string]resource.Quantity {
	if isInit {
		if rt == "requests" {
			return s.InitMaxRequests
		}
		return s.InitMaxLimits
	}
	if rt == "requests" {
		return s.TotalRequests
	}
	return s.TotalLimits
}

func updateMax(dest, src map[string]resource.Quantity) {
	for k, v := range src {
		if current, exists := dest[k]; !exists || v.Cmp(current) > 0 {
			dest[k] = v.DeepCopy()
		}
	}
}

func sumValues(dest, src map[string]resource.Quantity) {
	for k, v := range src {
		if current, exists := dest[k]; exists {
			next := current.DeepCopy()
			next.Add(v)
			dest[k] = next
		} else {
			dest[k] = v.DeepCopy()
		}
	}
}

func calculateEffective(s *Summary) {
	mergeEffective(s.InitMaxRequests, s.TotalRequests, s.EffectiveRequests)
	mergeEffective(s.InitMaxLimits, s.TotalLimits, s.EffectiveLimits)
}

func mergeEffective(initMax, total, dest map[string]resource.Quantity) {
	keys := make(map[string]struct{}, len(initMax)+len(total))
	for k := range initMax {
		keys[k] = struct{}{}
	}
	for k := range total {
		keys[k] = struct{}{}
	}

	for k := range keys {
		initQty, hasInit := initMax[k]
		totalQty, hasTotal := total[k]
		switch {
		case hasInit && hasTotal:
			if totalQty.Cmp(initQty) > 0 {
				dest[k] = totalQty.DeepCopy()
			} else {
				dest[k] = initQty.DeepCopy()
			}
		case hasInit:
			dest[k] = initQty.DeepCopy()
		default:
			dest[k] = totalQty.DeepCopy()
		}
	}
}

func formatQuantity(m map[string]resource.Quantity, key string) string {
	q, ok := m[key]
	if !ok {
		return "0"
	}
	return q.String()
}

func (s *Summary) Format() string {
	var b strings.Builder
	keySet := make(map[string]struct{}, len(s.EffectiveRequests)+len(s.EffectiveLimits))
	for k := range s.EffectiveRequests {
		keySet[k] = struct{}{}
	}
	for k := range s.EffectiveLimits {
		keySet[k] = struct{}{}
	}

	resources := make([]string, 0, len(keySet))
	for k := range keySet {
		resources = append(resources, k)
	}
	sort.Strings(resources)

	for _, res := range resources {
		fmt.Fprintf(&b, "%s:\n", res)
		if _, exists := s.EffectiveRequests[res]; exists {
			fmt.Fprintf(&b, "  InitMax Requests: %s\n", formatQuantity(s.InitMaxRequests, res))
			fmt.Fprintf(&b, "  Total Requests:   %s\n", formatQuantity(s.TotalRequests, res))
			fmt.Fprintf(&b, "  Effective Request: %s\n", formatQuantity(s.EffectiveRequests, res))
		}

		if _, exists := s.EffectiveLimits[res]; exists {
			fmt.Fprintf(&b, "  InitMax Limits:   %s\n", formatQuantity(s.InitMaxLimits, res))
			fmt.Fprintf(&b, "  Total Limits:     %s\n", formatQuantity(s.TotalLimits, res))
			fmt.Fprintf(&b, "  Effective Limit:  %s\n", formatQuantity(s.EffectiveLimits, res))
		}
		b.WriteString("\n")
	}
	return b.String()
}
