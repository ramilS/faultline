package native

import (
	"context"
	"debug/dwarf"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ramilS/polundra/internal/sourcemap"
	"github.com/ramilS/polundra/internal/usage"
)

const (
	// Apple processes commonly load hundreds of system frameworks. Keep the
	// bound high enough that the application image is not silently discarded
	// while still limiting work on untrusted event payloads.
	maxImagesPerEvent = 512
	parsedCacheBudget = 128 << 20
)

type parsedObject struct {
	data   *dwarf.Data
	funcs  []functionRange
	vmaddr uint64
	size   int64
}

// imageLookup is what one event learned about an image, so the rest of its
// frames in that image neither query the repository nor parse it again.
type imageLookup struct {
	object *parsedObject
	err    error
}

type functionRange struct {
	low, high uint64
	name      string
}

type objectCache struct {
	mu    sync.Mutex
	m     map[string]*parsedObject
	bytes int64
}

type Resolver struct {
	repo     Repository
	fallback sourcemap.Resolver
	cache    objectCache
	used     *usage.Throttle
}

func NewResolver(repo Repository, fallback sourcemap.Resolver) *Resolver {
	return &Resolver{repo: repo, fallback: fallback, cache: objectCache{m: make(map[string]*parsedObject)}, used: usage.NewThrottle(usage.Interval, time.Now)}
}

type payloadFrame struct {
	InstructionAddr address         `json:"instruction_addr"`
	Function        string          `json:"function"`
	Filename        string          `json:"filename"`
	Lineno          *int            `json:"lineno"`
	InApp           bool            `json:"in_app"`
	Vars            json.RawMessage `json:"vars"`
}

type payloadException struct {
	Type       string `json:"type"`
	Value      string `json:"value"`
	Stacktrace *struct {
		Frames []payloadFrame `json:"frames"`
	} `json:"stacktrace"`
}

type debugImage struct {
	Type      string  `json:"type"`
	DebugID   string  `json:"debug_id"`
	ImageAddr address `json:"image_addr"`
	ImageSize address `json:"image_size"`
}

type address struct {
	value uint64
	valid bool
}

func (a *address) UnmarshalJSON(raw []byte) error {
	a.value, a.valid = AddressFromJSON(raw)
	return nil
}

func AddressFromJSON(raw []byte) (uint64, bool) {
	text := strings.TrimSpace(string(raw))
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		text = text[1 : len(text)-1]
	}
	return parseAddress(text)
}

func (r *Resolver) Resolve(ctx context.Context, in sourcemap.EventInput) (*sourcemap.Exception, error) {
	var payload struct {
		Exception *sourcemap.ExceptionValues[payloadException] `json:"exception"`
		DebugMeta struct {
			Images []debugImage `json:"images"`
		} `json:"debug_meta"`
	}
	if json.Unmarshal(in.Payload, &payload) != nil || payload.Exception == nil || len(payload.Exception.Values) == 0 {
		return r.fallback.Resolve(ctx, in)
	}
	images := validImages(payload.DebugMeta.Images)
	if len(images) == 0 || r.repo == nil {
		return r.fallback.Resolve(ctx, in)
	}
	var firstFailure error
	var resolvedAny bool
	var head *sourcemap.Exception
	looked := make(map[string]imageLookup)
	for _, value := range payload.Exception.Values {
		exception := &sourcemap.Exception{Type: value.Type, Value: value.Value, Cause: head}
		if value.Stacktrace != nil {
			for _, source := range slices.Backward(value.Stacktrace.Frames) {
				frame := sourcemap.Frame{
					Generated: sourcemap.Position{Function: source.Function, Filename: source.Filename, InApp: source.InApp},
					Vars:      sourcemap.FrameVars(source.Vars),
				}
				if source.Lineno != nil {
					frame.Generated.Line = *source.Lineno
				}
				address, ok := source.InstructionAddr.value, source.InstructionAddr.valid
				if !ok {
					exception.Frames = append(exception.Frames, frame)
					continue
				}
				image, ok := imageFor(images, address)
				if !ok {
					exception.Frames = append(exception.Frames, frame)
					continue
				}
				object, first, err := r.objectFor(ctx, in.ProjectID, image.DebugID, looked)
				if err == nil && first {
					if err := r.recordUse(ctx, in.ProjectID, image.DebugID, in.Release); err != nil && firstFailure == nil {
						firstFailure = err
					}
				}
				if errors.Is(err, ErrNotFound) {
					exception.Frames = append(exception.Frames, frame)
					continue
				}
				if err != nil {
					if firstFailure == nil {
						firstFailure = err
					}
					exception.Frames = append(exception.Frames, frame)
					continue
				}
				if original, ok := resolvePC(object, image.pc(address, object), source.InApp); ok {
					frame.Original = original
					resolvedAny = true
				}
				exception.Frames = append(exception.Frames, frame)
			}
		}
		head = exception
	}
	if !resolvedAny {
		fallback, err := r.fallback.Resolve(ctx, in)
		return fallback, errors.Join(firstFailure, err)
	}
	return head, firstFailure
}

type Image struct {
	DebugID   string
	Base, End uint64
}

func (image Image) pc(address uint64, object *parsedObject) uint64 {
	return address - image.Base + object.vmaddr
}

func ImagesFromDebugMeta(raw []byte) []Image {
	var meta struct {
		Images []debugImage `json:"images"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return nil
	}
	return validImages(meta.Images)
}

func (r *Resolver) FunctionNames(ctx context.Context, projectID int64, release string, images []Image, addresses []uint64) ([]string, error) {
	names := make([]string, len(addresses))
	if r.repo == nil {
		return names, nil
	}
	var failures []error
	looked := make(map[string]imageLookup)
	for index, address := range addresses {
		image, ok := imageFor(images, address)
		if !ok {
			continue
		}
		object, first, err := r.objectFor(ctx, projectID, image.DebugID, looked)
		if err == nil && first {
			if err := r.recordUse(ctx, projectID, image.DebugID, release); err != nil {
				failures = append(failures, err)
			}
		}
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			if first {
				failures = append(failures, err)
			}
			continue
		}
		if function := functionAt(object, image.pc(address, object)); function != nil {
			names[index] = function.name
		}
	}
	return names, errors.Join(failures...)
}

func validImages(input []debugImage) []Image {
	if len(input) > maxImagesPerEvent {
		input = input[:maxImagesPerEvent]
	}
	result := make([]Image, 0, len(input))
	for _, image := range input {
		if image.Type != "macho" && image.Type != "apple" {
			continue
		}
		parsed, err := uuid.Parse(image.DebugID)
		if err != nil {
			continue
		}
		base, ok := image.ImageAddr.value, image.ImageAddr.valid
		if !ok {
			continue
		}
		size, ok := image.ImageSize.value, image.ImageSize.valid
		if !ok || size == 0 || base > ^uint64(0)-size {
			continue
		}
		result = append(result, Image{DebugID: parsed.String(), Base: base, End: base + size})
	}
	return result
}

func parseAddress(value string) (uint64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(value, 0, 64)
	return n, err == nil
}

func imageFor(images []Image, address uint64) (Image, bool) {
	for _, image := range images {
		if address >= image.Base && address < image.End {
			return image, true
		}
	}
	return Image{}, false
}

// objectFor resolves an image once per event; looked holds what earlier frames
// of the same event already found. first reports that this call did the
// lookup, so the caller records the use once per event.
func (r *Resolver) objectFor(ctx context.Context, projectID int64, debugID string, looked map[string]imageLookup) (object *parsedObject, first bool, err error) {
	if found, ok := looked[debugID]; ok {
		return found.object, false, found.err
	}
	object, err = r.lookup(ctx, projectID, debugID)
	looked[debugID] = imageLookup{object: object, err: err}
	return object, true, err
}

// recordUse tells the repository about a use at most once per usage.Interval
// and release, so retention keeps debug files that crashes still need; a failed write is
// reported and retried on the next use.
func (r *Resolver) recordUse(ctx context.Context, projectID int64, debugID, release string) error {
	release = usage.ReleaseLabel(release)
	key := cacheKey(projectID, debugID) + "/" + release
	if !r.used.Due(key) {
		return nil
	}
	if err := r.repo.MarkUsed(ctx, projectID, debugID, release); err != nil {
		r.used.Forget(key)
		return fmt.Errorf("mark native debug file %s used: %w", debugID, err)
	}
	return nil
}

// lookup checks the parsed cache before the repository: Find returns the whole
// compressed debug file. A debug id's content is immutable while it is stored
// (Put refuses different bytes under it), and Forget drops it once deleted, so
// the project and debug id are a sound cache key.
func (r *Resolver) lookup(ctx context.Context, projectID int64, debugID string) (*parsedObject, error) {
	key := cacheKey(projectID, debugID)
	r.cache.mu.Lock()
	cached := r.cache.m[key]
	r.cache.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	stored, err := r.repo.Find(ctx, projectID, debugID)
	if errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("find native debug file %s: %w", debugID, err)
	}
	object, err := r.load(key, stored)
	if err != nil {
		return nil, fmt.Errorf("read native debug file %s: %w", debugID, err)
	}
	return object, nil
}

// Forget drops a deleted debug file from the cache: its debug id may be
// uploaded again with different content.
func (r *Resolver) Forget(projectID int64, debugID string) {
	key := cacheKey(projectID, debugID)
	r.cache.mu.Lock()
	defer r.cache.mu.Unlock()
	if cached, ok := r.cache.m[key]; ok {
		r.cache.bytes -= cached.size
		delete(r.cache.m, key)
	}
}

func cacheKey(projectID int64, debugID string) string {
	return fmt.Sprintf("%d/%s", projectID, debugID)
}

func (r *Resolver) load(key string, stored Stored) (*parsedObject, error) {
	body, err := decompress(stored)
	if err != nil {
		return nil, err
	}
	file, closeFile, err := openObject(body, stored.ObjectIndex)
	if err != nil {
		return nil, err
	}
	defer func() { _ = closeFile() }()
	data, err := file.DWARF()
	if err != nil {
		return nil, err
	}
	parsed := &parsedObject{data: data, vmaddr: stored.VMAddr, size: stored.UncompressedBytes}
	reader := data.Reader()
	for {
		entry, err := reader.Next()
		if err != nil {
			return nil, err
		}
		if entry == nil {
			break
		}
		if entry.Tag != dwarf.TagSubprogram {
			continue
		}
		name, _ := entry.Val(dwarf.AttrName).(string)
		if name == "" {
			name, _ = entry.Val(dwarf.AttrLinkageName).(string)
		}
		if name == "" {
			continue
		}
		ranges, err := data.Ranges(entry)
		if err != nil {
			return nil, err
		}
		for _, span := range ranges {
			if span[1] > span[0] {
				parsed.funcs = append(parsed.funcs, functionRange{span[0], span[1], name})
			}
		}
	}
	r.cache.mu.Lock()
	if existing := r.cache.m[key]; existing != nil {
		r.cache.mu.Unlock()
		return existing, nil
	}
	if stored.UncompressedBytes <= parsedCacheBudget && r.cache.bytes+stored.UncompressedBytes > parsedCacheBudget {
		clear(r.cache.m)
		r.cache.bytes = 0
	}
	if stored.UncompressedBytes <= parsedCacheBudget {
		r.cache.m[key] = parsed
		r.cache.bytes += stored.UncompressedBytes
	}
	r.cache.mu.Unlock()
	return parsed, nil
}

func functionAt(object *parsedObject, pc uint64) *functionRange {
	var best *functionRange
	for i := range object.funcs {
		span := &object.funcs[i]
		if pc >= span.low && pc < span.high && (best == nil || span.high-span.low < best.high-best.low) {
			best = span
		}
	}
	return best
}

func resolvePC(object *parsedObject, pc uint64, inApp bool) (*sourcemap.Position, bool) {
	best := functionAt(object, pc)
	if best == nil {
		return nil, false
	}
	position := &sourcemap.Position{Function: best.name, InApp: inApp}
	reader := object.data.Reader()
	entry, err := reader.SeekPC(pc)
	if err == nil && entry != nil {
		if lines, err := object.data.LineReader(entry); err == nil && lines != nil {
			var line dwarf.LineEntry
			if lines.SeekPC(pc, &line) == nil && line.File != nil {
				position.Filename = line.File.Name
				position.Line = line.Line
				position.Column = line.Column
			}
		}
	}
	return position, true
}
