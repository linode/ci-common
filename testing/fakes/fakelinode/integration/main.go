package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
	"github.com/linode/linodego/v3"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	flag.Parse()

	api := fakelinode.NewAPI()
	if err := api.Inject(linodego.Region{
		ID:     "us-test",
		Status: "ok",
		Capabilities: []string{
			string(linodego.CapabilityLinodes),
			string(linodego.CapabilityBlockStorageEncryption),
		},
	}); err != nil {
		log.Fatal(err)
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(api),
		ReadHeaderTimeout: 5 * time.Second,
	}

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fake Linode API listening on %s", listener.Addr())
	log.Fatal(server.Serve(listener))
}

func newHandler(api *fakelinode.API) http.Handler {
	mux := http.NewServeMux()

	// Store a local mutex for incrementing instance IDs safely across concurrent requests
	var mu sync.Mutex
	var nextInstanceID int

	mux.HandleFunc("/v4/linode/instances", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodPost) {
			return
		}
		opts, ok := decodeBody[linodego.InstanceCreateOptions](w, r)
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		instances, err := api.ListInstances(r.Context(), nil)
		if err != nil {
			writeError(w, err)
			return
		}
		for {
			nextInstanceID++
			if !slices.ContainsFunc(instances, func(instance linodego.Instance) bool {
				return instance.ID == nextInstanceID
			}) {
				break
			}
		}
		status := linodego.InstanceRunning
		if opts.Booted != nil && !*opts.Booted {
			status = linodego.InstanceOffline
		}
		instance := fakelinode.Instance{
			ID: nextInstanceID, Label: opts.Label, Region: opts.Region, Type: opts.Type,
			Image: opts.Image, Tags: opts.Tags, Status: status,
			InterfaceGeneration: opts.InterfaceGeneration, DiskEncryption: opts.DiskEncryption,
		}
		if err := api.Inject(instance); err != nil {
			writeError(w, err)
			return
		}
		created, err := api.Mutate(instance.ID, func(*fakelinode.Instance) {})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, responseInstance(created.Instance))
	})

	mux.HandleFunc("/v4/linode/instances/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodGet, http.MethodDelete) {
			return
		}
		id, ok := resourceID(w, r, "instance")
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		instance, err := api.GetInstance(r.Context(), id)
		if err != nil {
			writeError(w, err)
			return
		}
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, responseInstance(*instance))
			return
		}

		// Delete Instance
		volumes, err := api.ListInstanceVolumes(r.Context(), id, nil)
		if err != nil {
			writeError(w, err)
			return
		}
		for _, volume := range volumes {
			if err := api.DetachVolume(r.Context(), volume.ID); err != nil {
				writeError(w, err)
				return
			}
			if _, err := api.Mutate(volume.ID, func(vol *linodego.Volume) { vol.LinodeLabel = "" }); err != nil {
				writeError(w, err)
				return
			}
		}
		if err := api.Remove(fakelinode.Instance{ID: id}); err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, struct{}{})
	})

	mux.HandleFunc("/v4/linode/instances/{id}/configs", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodPost) {
			return
		}
		id, ok := resourceID(w, r, "instance")
		if !ok {
			return
		}
		opts, ok := decodeBody[linodego.InstanceConfigCreateOptions](w, r)
		if !ok {
			return
		}
		if _, err := api.GetInstance(r.Context(), id); err != nil {
			writeError(w, err)
			return
		}
		now := time.Now()
		config := linodego.InstanceConfig{
			Label: opts.Label, Comments: opts.Comments,
			Devices: &opts.Devices, Helpers: opts.Helpers, MemoryLimit: opts.MemoryLimit,
			Kernel: opts.Kernel, RunLevel: opts.RunLevel, VirtMode: opts.VirtMode,
			Created: &now, Updated: &now,
		}
		if opts.RootDevice != nil {
			config.RootDevice = *opts.RootDevice
		}
		if opts.InitRD != 0 {
			config.InitRD = &opts.InitRD
		}
		_, err := api.Mutate(id, func(instance *fakelinode.Instance) {
			if instance.Configs == nil {
				instance.Configs = make(map[int]linodego.InstanceConfig)
			}
			for config.ID = 1; ; config.ID++ {
				if _, exists := instance.Configs[config.ID]; !exists {
					break
				}
			}
			instance.Configs[config.ID] = config
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, instanceConfigResponse{
			InstanceConfig: config, Created: apiTime(config.Created), Updated: apiTime(config.Updated),
		})
	})

	mux.HandleFunc("/v4/regions", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodGet) {
			return
		}
		page, pageSize, ok := listOptions(w, r)
		if !ok {
			return
		}
		region, err := api.GetRegion(r.Context(), "us-test")
		if err != nil {
			writeError(w, err)
			return
		}
		writePage(w, page, pageSize, []linodego.Region{*region})
	})

	mux.HandleFunc("/v4/regions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodGet) {
			return
		}
		region, err := api.GetRegion(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, region)
	})

	mux.HandleFunc("/v4/volumes", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			page, pageSize, ok := listOptions(w, r)
			if !ok {
				return
			}
			volumes, err := api.ListVolumes(r.Context(), nil)
			if err != nil {
				writeError(w, err)
				return
			}
			slices.SortFunc(volumes, func(a, b linodego.Volume) int { return cmp.Compare(a.ID, b.ID) })
			result := make([]volumeResponse, 0, len(volumes))
			for _, volume := range volumes {
				result = append(result, responseVolume(volume))
			}
			writePage(w, page, pageSize, result)
		case http.MethodPost:
			opts, ok := decodeBody[linodego.VolumeCreateOptions](w, r)
			if !ok {
				return
			}
			volume, err := api.CreateVolume(r.Context(), opts)
			if err != nil {
				writeError(w, err)
				return
			}
			// Set status to active following successful creation
			volume, err = api.Mutate(volume.ID, func(vol *linodego.Volume) {
				vol.Status = linodego.VolumeActive
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, responseVolume(*volume))
		default:
			methodNotAllowed(w, http.MethodGet, http.MethodPost)
		}
	})

	mux.HandleFunc("/v4/volumes/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodGet, http.MethodPut, http.MethodDelete) {
			return
		}
		id, ok := volumeID(w, r)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			volume, err := api.GetVolume(r.Context(), id)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, responseVolume(*volume))
		case http.MethodPut:
			opts, ok := decodeBody[linodego.VolumeUpdateOptions](w, r)
			if !ok {
				return
			}
			volume, err := api.UpdateVolume(r.Context(), id, opts)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, responseVolume(*volume))
		case http.MethodDelete:
			if err := api.DeleteVolume(r.Context(), id); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, struct{}{})
		}
	})

	mux.HandleFunc("/v4/volumes/{id}/resize", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodPost) {
			return
		}
		id, ok := volumeID(w, r)
		if !ok {
			return
		}
		opts, ok := decodeBody[linodego.VolumeResizeOptions](w, r)
		if !ok {
			return
		}
		if err := api.ResizeVolume(r.Context(), id, opts); err != nil {
			writeError(w, err)
			return
		}
		// Set status to active following successful resize
		_, err := api.Mutate(id, func(vol *linodego.Volume) {
			vol.Status = linodego.VolumeActive
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, struct{}{})
	})

	mux.HandleFunc("/v4/volumes/{id}/attach", func(w http.ResponseWriter, r *http.Request) {
		if !allowMethod(w, r, http.MethodPost) {
			return
		}
		id, ok := volumeID(w, r)
		if !ok {
			return
		}
		opts, ok := decodeBody[linodego.VolumeAttachOptions](w, r)
		if !ok {
			return
		}
		if opts.LinodeID <= 0 {
			writeAPIError(w, http.StatusBadRequest, "Invalid instance ID")
			return
		}
		mu.Lock()
		defer mu.Unlock()
		instance, err := api.GetInstance(r.Context(), opts.LinodeID)
		if err != nil {
			writeError(w, err)
			return
		}
		if opts.ConfigID != 0 && !api.HasInstanceConfig(instance.ID, opts.ConfigID) {
			writeAPIError(w, http.StatusNotFound, "Instance configuration not found")
			return
		}
		if _, err := api.AttachVolume(r.Context(), id, &opts); err != nil {
			writeError(w, err)
			return
		}
		volume, err := api.Mutate(id, func(vol *linodego.Volume) { vol.LinodeLabel = instance.Label })
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, responseVolume(*volume))
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeAPIError(w, http.StatusNotFound, "Endpoint not implemented")
	})

	return mux
}

type instanceResponse struct {
	linodego.Instance
	Created *string `json:"created"`
	Updated *string `json:"updated"`
}

func responseInstance(instance linodego.Instance) instanceResponse {
	return instanceResponse{Instance: instance, Created: apiTime(instance.Created), Updated: apiTime(instance.Updated)}
}

type instanceConfigResponse struct {
	linodego.InstanceConfig
	Created *string `json:"created"`
	Updated *string `json:"updated"`
}

type volumeResponse struct {
	linodego.Volume
	Created *string `json:"created"`
	Updated *string `json:"updated"`
}

func responseVolume(volume linodego.Volume) volumeResponse {
	return volumeResponse{Volume: volume, Created: apiTime(volume.Created), Updated: apiTime(volume.Updated)}
}

func apiTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	value := t.UTC().Format("2006-01-02T15:04:05")
	return &value
}

func volumeID(w http.ResponseWriter, r *http.Request) (int, bool) {
	return resourceID(w, r, "volume")
}

func resourceID(w http.ResponseWriter, r *http.Request, resource string) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "Invalid "+resource+" ID")
		return 0, false
	}
	return id, true
}

func decodeBody[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var zero T
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	var value *T
	if err := decoder.Decode(&value); err != nil || value == nil {
		writeAPIError(w, http.StatusBadRequest, "Expected a JSON object")
		return zero, false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "Expected a single JSON object")
		return zero, false
	}
	return *value, true
}

func listOptions(w http.ResponseWriter, r *http.Request) (int, int, bool) {
	if r.Header.Get("X-Filter") != "" {
		writeAPIError(w, http.StatusBadRequest, "Filtering is not implemented")
		return 0, 0, false
	}
	for key := range r.URL.Query() {
		if key != "page" && key != "page_size" {
			writeAPIError(w, http.StatusBadRequest, "Unsupported query parameter: "+key)
			return 0, 0, false
		}
	}
	page, pageSize := 1, 100
	for _, option := range []struct {
		name   string
		target *int
	}{{"page", &page}, {"page_size", &pageSize}} {
		if raw, exists := r.URL.Query()[option.name]; exists {
			if len(raw) != 1 {
				writeAPIError(w, http.StatusBadRequest, "Invalid "+option.name)
				return 0, 0, false
			}
			value, err := strconv.Atoi(raw[0])
			if err != nil || value < 1 || (option.name == "page_size" && value > 500) {
				writeAPIError(w, http.StatusBadRequest, "Invalid "+option.name)
				return 0, 0, false
			}
			*option.target = value
		}
	}
	return page, pageSize, true
}

func writePage[T any](w http.ResponseWriter, page, pageSize int, values []T) {
	pages := (len(values) + pageSize - 1) / pageSize
	start := len(values)
	if page <= pages {
		start = (page - 1) * pageSize
	}
	end := min(start+pageSize, len(values))
	writeJSON(w, http.StatusOK, struct {
		Data    []T `json:"data"`
		Page    int `json:"page"`
		Pages   int `json:"pages"`
		Results int `json:"results"`
	}{values[start:end], page, pages, len(values)})
}

func allowMethod(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	if slices.Contains(methods, r.Method) {
		return true
	}
	methodNotAllowed(w, methods...)
	return false
}

func methodNotAllowed(w http.ResponseWriter, methods ...string) {
	for _, method := range methods {
		w.Header().Add("Allow", method)
	}
	writeAPIError(w, http.StatusMethodNotAllowed, "Method not allowed")
}

func writeError(w http.ResponseWriter, err error) {
	var apiErr *linodego.Error
	if errors.As(err, &apiErr) && apiErr.Code >= 400 && apiErr.Code <= 599 {
		writeAPIError(w, apiErr.Code, apiErr.Message)
		return
	}
	log.Printf("fake API error: %v", err)
	writeAPIError(w, http.StatusInternalServerError, "Internal server error")
}

func writeAPIError(w http.ResponseWriter, status int, reason string) {
	writeJSON(w, status, linodego.APIError{Errors: []linodego.APIErrorReason{{Reason: reason}}})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		log.Printf("encoding HTTP response: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := fmt.Fprintln(w, string(data)); err != nil {
		log.Printf("writing HTTP response: %v", err)
	}
}
