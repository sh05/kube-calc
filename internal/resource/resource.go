package resource

import (
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Options configures optional Kubernetes resource calculation rules.
type Options struct {
	ApplyLimitsAsDefaultRequests bool
	ExcludeOverhead              bool
}

type Summary struct {
	ContainerRequests map[string]resource.Quantity
	ContainerLimits   map[string]resource.Quantity
	SidecarRequests   map[string]resource.Quantity
	SidecarLimits     map[string]resource.Quantity
	InitMaxRequests   map[string]resource.Quantity
	InitMaxLimits     map[string]resource.Quantity
	PodLevelRequests  map[string]resource.Quantity
	PodLevelLimits    map[string]resource.Quantity
	Overhead          map[string]resource.Quantity
	EffectiveRequests map[string]resource.Quantity
	EffectiveLimits   map[string]resource.Quantity
}

func NewSummary() *Summary {
	return &Summary{
		ContainerRequests: make(map[string]resource.Quantity),
		ContainerLimits:   make(map[string]resource.Quantity),
		SidecarRequests:   make(map[string]resource.Quantity),
		SidecarLimits:     make(map[string]resource.Quantity),
		InitMaxRequests:   make(map[string]resource.Quantity),
		InitMaxLimits:     make(map[string]resource.Quantity),
		PodLevelRequests:  make(map[string]resource.Quantity),
		PodLevelLimits:    make(map[string]resource.Quantity),
		Overhead:          make(map[string]resource.Quantity),
		EffectiveRequests: make(map[string]resource.Quantity),
		EffectiveLimits:   make(map[string]resource.Quantity),
	}
}

func Aggregate(podSpec map[string]interface{}) (*Summary, error) {
	return AggregateWithOptions(podSpec, Options{})
}

func AggregateWithOptions(podSpec map[string]interface{}, opts Options) (*Summary, error) {
	s := NewSummary()

	if err := processInitContainers(podSpec, s, opts); err != nil {
		return nil, err
	}

	if err := processRegularContainers(podSpec, s, opts); err != nil {
		return nil, err
	}

	if err := processPodLevelResources(podSpec, s, opts); err != nil {
		return nil, err
	}

	if err := processOverhead(podSpec, s); err != nil {
		return nil, err
	}

	calculateEffective(s, opts)
	return s, nil
}

func processInitContainers(podSpec map[string]interface{}, s *Summary, opts Options) error {
	containers, found, err := unstructured.NestedSlice(podSpec, "initContainers")
	if err != nil {
		return fmt.Errorf("failed to get initContainers: %w", err)
	}
	if !found {
		return nil
	}

	for i, c := range containers {
		container, ok := c.(map[string]interface{})
		if !ok {
			continue
		}

		name := containerName(container, "initContainers", i)
		reqMap, limMap, err := parseContainerResources(name, container, opts)
		if err != nil {
			return err
		}

		restartPolicy, _ := container["restartPolicy"].(string)
		if restartPolicy == "Always" {
			// KEP-753: Native sidecar stays running for subsequent init and app containers.
			sumValues(s.SidecarRequests, reqMap)
			sumValues(s.SidecarLimits, limMap)
			updateMax(s.InitMaxRequests, s.SidecarRequests)
			updateMax(s.InitMaxLimits, s.SidecarLimits)
		} else {
			updateMax(s.InitMaxRequests, addMaps(s.SidecarRequests, reqMap))
			updateMax(s.InitMaxLimits, addMaps(s.SidecarLimits, limMap))
		}
	}
	return nil
}

func processRegularContainers(podSpec map[string]interface{}, s *Summary, opts Options) error {
	containers, found, err := unstructured.NestedSlice(podSpec, "containers")
	if err != nil {
		return fmt.Errorf("failed to get containers: %w", err)
	}
	if !found {
		return nil
	}

	for i, c := range containers {
		container, ok := c.(map[string]interface{})
		if !ok {
			continue
		}

		name := containerName(container, "containers", i)
		reqMap, limMap, err := parseContainerResources(name, container, opts)
		if err != nil {
			return err
		}

		sumValues(s.ContainerRequests, reqMap)
		sumValues(s.ContainerLimits, limMap)
	}
	return nil
}

func processPodLevelResources(podSpec map[string]interface{}, s *Summary, opts Options) error {
	rawRes, exists := podSpec["resources"]
	if !exists || rawRes == nil {
		return nil
	}

	res, ok := rawRes.(map[string]interface{})
	if !ok {
		return fmt.Errorf("pod spec.resources must be a map")
	}

	reqMap, err := parseResourceField("pod spec", res, "requests")
	if err != nil {
		return err
	}
	limMap, err := parseResourceField("pod spec", res, "limits")
	if err != nil {
		return err
	}

	if opts.ApplyLimitsAsDefaultRequests {
		applyDefaultRequests(reqMap, limMap)
	}

	sumValues(s.PodLevelRequests, reqMap)
	sumValues(s.PodLevelLimits, limMap)
	return nil
}

func processOverhead(podSpec map[string]interface{}, s *Summary) error {
	rawOverhead, exists := podSpec["overhead"]
	if !exists || rawOverhead == nil {
		return nil
	}

	overheadMap, ok := rawOverhead.(map[string]interface{})
	if !ok {
		return fmt.Errorf("pod spec.overhead must be a map")
	}

	parsed, err := parseQuantityMap("pod spec", "overhead", overheadMap)
	if err != nil {
		return err
	}
	for k, v := range parsed {
		s.Overhead[k] = v
	}
	return nil
}

func containerName(container map[string]interface{}, field string, idx int) string {
	name, _ := container["name"].(string)
	if name == "" {
		return fmt.Sprintf("%s[%d]", field, idx)
	}
	return name
}

func parseContainerResources(name string, container map[string]interface{}, opts Options) (map[string]resource.Quantity, map[string]resource.Quantity, error) {
	rawRes, exists := container["resources"]
	if !exists || rawRes == nil {
		return map[string]resource.Quantity{}, map[string]resource.Quantity{}, nil
	}

	res, ok := rawRes.(map[string]interface{})
	if !ok {
		return nil, nil, fmt.Errorf("container %q: resources must be a map", name)
	}

	scope := fmt.Sprintf("container %q", name)
	reqMap, err := parseResourceField(scope, res, "requests")
	if err != nil {
		return nil, nil, err
	}
	limMap, err := parseResourceField(scope, res, "limits")
	if err != nil {
		return nil, nil, err
	}

	if opts.ApplyLimitsAsDefaultRequests {
		applyDefaultRequests(reqMap, limMap)
	}

	return reqMap, limMap, nil
}

func parseResourceField(scope string, res map[string]interface{}, rt string) (map[string]resource.Quantity, error) {
	raw, exists := res[rt]
	if !exists || raw == nil {
		return map[string]resource.Quantity{}, nil
	}

	resources, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("%s: %s must be a map", scope, rt)
	}

	return parseQuantityMap(scope, rt, resources)
}

func parseQuantityMap(scope, rt string, resources map[string]interface{}) (map[string]resource.Quantity, error) {
	qtyMap := make(map[string]resource.Quantity, len(resources))
	for k, v := range resources {
		valStr := fmt.Sprintf("%v", v)
		qty, err := resource.ParseQuantity(valStr)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid %s.%s quantity %q: %w", scope, rt, k, valStr, err)
		}
		if qty.Sign() < 0 {
			return nil, fmt.Errorf("%s: invalid %s.%s quantity %q: must not be negative", scope, rt, k, valStr)
		}
		qtyMap[k] = qty
	}
	return qtyMap, nil
}

func applyDefaultRequests(requests, limits map[string]resource.Quantity) {
	for k, v := range limits {
		if _, exists := requests[k]; !exists {
			requests[k] = v
		}
	}
}

func addMaps(a, b map[string]resource.Quantity) map[string]resource.Quantity {
	out := make(map[string]resource.Quantity, len(a)+len(b))
	sumValues(out, a)
	sumValues(out, b)
	return out
}

func updateMax(dest, src map[string]resource.Quantity) {
	for k, v := range src {
		if current, exists := dest[k]; !exists || v.Cmp(current) > 0 {
			dest[k] = v
		}
	}
}

func sumValues(dest, src map[string]resource.Quantity) {
	for k, v := range src {
		if current, exists := dest[k]; exists {
			next := current
			next.Add(v)
			dest[k] = next
		} else {
			dest[k] = v
		}
	}
}

func calculateEffective(s *Summary, opts Options) {
	runningReq := addMaps(s.ContainerRequests, s.SidecarRequests)
	runningLim := addMaps(s.ContainerLimits, s.SidecarLimits)

	mergeEffective(s.InitMaxRequests, runningReq, s.EffectiveRequests)
	mergeEffective(s.InitMaxLimits, runningLim, s.EffectiveLimits)

	// KEP-2837: Non-zero Pod-level resources override container-aggregated values for those keys.
	for k, v := range s.PodLevelRequests {
		if !v.IsZero() {
			s.EffectiveRequests[k] = v
		}
	}
	for k, v := range s.PodLevelLimits {
		if !v.IsZero() {
			s.EffectiveLimits[k] = v
		}
	}

	// Match k8s.io/component-helpers/resource: add overhead only to non-zero effective entries.
	if !opts.ExcludeOverhead {
		for k, ov := range s.Overhead {
			if val, ok := s.EffectiveRequests[k]; ok && !val.IsZero() {
				next := val
				next.Add(ov)
				s.EffectiveRequests[k] = next
			}
			if val, ok := s.EffectiveLimits[k]; ok && !val.IsZero() {
				next := val
				next.Add(ov)
				s.EffectiveLimits[k] = next
			}
		}
	}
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
				dest[k] = totalQty
			} else {
				dest[k] = initQty
			}
		case hasInit:
			dest[k] = initQty
		default:
			dest[k] = totalQty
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
			if len(s.SidecarRequests) > 0 {
				fmt.Fprintf(&b, "  Sidecar Requests: %s\n", formatQuantity(s.SidecarRequests, res))
			}
			fmt.Fprintf(&b, "  Container Requests: %s\n", formatQuantity(s.ContainerRequests, res))
			if _, hasPodLevel := s.PodLevelRequests[res]; hasPodLevel {
				fmt.Fprintf(&b, "  Pod-level Request: %s\n", formatQuantity(s.PodLevelRequests, res))
			}
			fmt.Fprintf(&b, "  Effective Request: %s\n", formatQuantity(s.EffectiveRequests, res))
		}

		if _, exists := s.EffectiveLimits[res]; exists {
			fmt.Fprintf(&b, "  InitMax Limits:   %s\n", formatQuantity(s.InitMaxLimits, res))
			if len(s.SidecarLimits) > 0 {
				fmt.Fprintf(&b, "  Sidecar Limits:   %s\n", formatQuantity(s.SidecarLimits, res))
			}
			fmt.Fprintf(&b, "  Container Limits:   %s\n", formatQuantity(s.ContainerLimits, res))
			if _, hasPodLevel := s.PodLevelLimits[res]; hasPodLevel {
				fmt.Fprintf(&b, "  Pod-level Limit:  %s\n", formatQuantity(s.PodLevelLimits, res))
			}
			fmt.Fprintf(&b, "  Effective Limit:  %s\n", formatQuantity(s.EffectiveLimits, res))
		}

		if _, hasOverhead := s.Overhead[res]; hasOverhead {
			fmt.Fprintf(&b, "  Overhead:         %s\n", formatQuantity(s.Overhead, res))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// ResourceTotals represents aggregated resource requests and limits.
type ResourceTotals struct {
	Requests map[string]resource.Quantity
	Limits   map[string]resource.Quantity
}

// MultiplyQuantity multiplies q by factor using binary exponentiation to preserve precision and format.
func MultiplyQuantity(q resource.Quantity, factor int64) resource.Quantity {
	if factor <= 0 {
		var zero resource.Quantity
		zero.Format = q.Format
		return zero
	}
	if factor == 1 {
		return q
	}

	var result resource.Quantity
	result.Format = q.Format
	addend := q
	n := factor
	for n > 0 {
		if n&1 == 1 {
			result.Add(addend)
		}
		n >>= 1
		if n > 0 {
			addend.Add(addend)
		}
	}
	return result
}

// ScaleEffective returns effective requests and limits multiplied by replicas.
func (s *Summary) ScaleEffective(replicas int64) ResourceTotals {
	totals := ResourceTotals{
		Requests: make(map[string]resource.Quantity, len(s.EffectiveRequests)),
		Limits:   make(map[string]resource.Quantity, len(s.EffectiveLimits)),
	}
	for k, v := range s.EffectiveRequests {
		totals.Requests[k] = MultiplyQuantity(v, replicas)
	}
	for k, v := range s.EffectiveLimits {
		totals.Limits[k] = MultiplyQuantity(v, replicas)
	}
	return totals
}

// SumTotals sums multiple ResourceTotals into a single ResourceTotals.
func SumTotals(items ...ResourceTotals) ResourceTotals {
	out := ResourceTotals{
		Requests: make(map[string]resource.Quantity),
		Limits:   make(map[string]resource.Quantity),
	}
	for _, item := range items {
		sumValues(out.Requests, item.Requests)
		sumValues(out.Limits, item.Limits)
	}
	return out
}

// Format renders ResourceTotals in a deterministic sorted layout.
func (t ResourceTotals) Format() string {
	var b strings.Builder
	keySet := make(map[string]struct{}, len(t.Requests)+len(t.Limits))
	for k := range t.Requests {
		keySet[k] = struct{}{}
	}
	for k := range t.Limits {
		keySet[k] = struct{}{}
	}

	resources := make([]string, 0, len(keySet))
	for k := range keySet {
		resources = append(resources, k)
	}
	sort.Strings(resources)

	for _, res := range resources {
		fmt.Fprintf(&b, "%s:\n", res)
		if _, exists := t.Requests[res]; exists {
			fmt.Fprintf(&b, "  Requests: %s\n", formatQuantity(t.Requests, res))
		}
		if _, exists := t.Limits[res]; exists {
			fmt.Fprintf(&b, "  Limits:   %s\n", formatQuantity(t.Limits, res))
		}
		b.WriteString("\n")
	}
	return b.String()
}
