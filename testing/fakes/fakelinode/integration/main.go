package main

import (
	"context"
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
	"time"

	"github.com/linode/linodego/v3"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
)

const (
	readHeaderTimeout  = 5 * time.Second
	maxRequestBodySize = 1 << 20
	minPageSize        = 25
	maxPageSize        = 500
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	flag.Parse()

	api := fakelinode.NewAPI()
	region, err := api.Inject(linodego.Region{
		Status: "ok",
		Capabilities: []string{
			string(linodego.CapabilityLinodes),
			string(linodego.CapabilityBlockStorageEncryption),
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(api, region.ID),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fake Linode API listening on %s", listener.Addr())
	log.Fatal(server.Serve(listener))
}

func newHandler(api *fakelinode.API, regionID string) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/v4/linode/instances", func(writer http.ResponseWriter, request *http.Request) {
		handleInstances(api, writer, request)
	})
	mux.HandleFunc("/v4/linode/instances/{id}", func(writer http.ResponseWriter, request *http.Request) {
		handleInstance(api, writer, request)
	})
	mux.HandleFunc("/v4/linode/instances/{id}/configs", func(writer http.ResponseWriter, request *http.Request) {
		handleInstanceConfigs(api, writer, request)
	})
	mux.HandleFunc("/v4/linode/instances/{id}/volumes", func(writer http.ResponseWriter, request *http.Request) {
		handleInstanceVolumes(api, writer, request)
	})
	mux.HandleFunc("/v4/linode/instances/{id}/disks", func(writer http.ResponseWriter, request *http.Request) {
		handleInstanceDisks(api, writer, request)
	})
	mux.HandleFunc("/v4/regions", func(writer http.ResponseWriter, request *http.Request) {
		handleRegions(api, regionID, writer, request)
	})
	mux.HandleFunc("/v4/regions/{id}", func(writer http.ResponseWriter, request *http.Request) {
		handleRegion(api, writer, request)
	})
	mux.HandleFunc("/v4/volumes", func(writer http.ResponseWriter, request *http.Request) {
		handleVolumes(api, writer, request)
	})
	mux.HandleFunc("/v4/volumes/{id}", func(writer http.ResponseWriter, request *http.Request) {
		handleVolume(api, writer, request)
	})
	mux.HandleFunc("/v4/volumes/{id}/resize", func(writer http.ResponseWriter, request *http.Request) {
		handleVolumeResize(api, writer, request)
	})
	mux.HandleFunc("/v4/volumes/{id}/attach", func(writer http.ResponseWriter, request *http.Request) {
		handleVolumeAttach(api, writer, request)
	})
	mux.HandleFunc("/v4/volumes/{id}/detach", func(writer http.ResponseWriter, request *http.Request) {
		handleVolumeDetach(api, writer, request)
	})
	mux.HandleFunc("/v4/volumes/{id}/clone", func(writer http.ResponseWriter, request *http.Request) {
		handleVolumeClone(api, writer, request)
	})
	mux.HandleFunc("/", handleUnsupported)

	return mux
}

func handleInstances(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet, http.MethodPost) {
		return
	}
	if request.Method == http.MethodGet {
		page, pageSize, ok := listOptions(writer, request)
		if !ok {
			return
		}
		instances, err := api.ListInstances(request.Context(), &linodego.ListOptions{Filter: request.Header.Get("X-Filter")})
		if err != nil {
			writeError(writer, err)
			return
		}
		result := make([]instanceResponse, 0, len(instances))
		for _, instance := range instances {
			result = append(result, responseInstance(instance))
		}
		writePage(writer, page, pageSize, result)
		return
	}
	opts, ok := decodeBody[linodego.InstanceCreateOptions](writer, request)
	if !ok {
		return
	}
	status := linodego.InstanceRunning
	if opts.Booted != nil && !*opts.Booted {
		status = linodego.InstanceOffline
	}
	instance := linodego.Instance{
		Label:               opts.Label,
		Region:              opts.Region,
		Type:                opts.Type,
		Image:               opts.Image,
		Tags:                opts.Tags,
		Status:              status,
		InterfaceGeneration: opts.InterfaceGeneration,
		DiskEncryption:      opts.DiskEncryption,
	}
	injected, err := api.Inject(instance)
	if err != nil {
		writeError(writer, err)
		return
	}
	created, err := api.Mutate(injected.ID, func(*linodego.Instance) {})
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseInstance(*created))
}

func handleInstance(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet, http.MethodDelete) {
		return
	}
	id, ok := resourceID(writer, request, "instance")
	if !ok {
		return
	}
	if request.Method == http.MethodGet {
		instance, err := api.GetInstance(request.Context(), id)
		if err != nil {
			writeError(writer, err)
			return
		}
		writeJSON(writer, http.StatusOK, responseInstance(*instance))
		return
	}
	if _, err := api.GetInstance(request.Context(), id); err != nil {
		writeError(writer, err)
		return
	}
	volumes, err := api.ListInstanceVolumes(request.Context(), id, nil)
	if err != nil {
		writeError(writer, err)
		return
	}
	for _, volume := range volumes {
		if err := api.DetachVolume(request.Context(), volume.ID); err != nil {
			writeError(writer, err)
			return
		}
		if _, err := api.Mutate(volume.ID, func(vol *linodego.Volume) { vol.LinodeLabel = "" }); err != nil {
			writeError(writer, err)
			return
		}
	}
	if err := api.Remove(linodego.Instance{ID: id}); err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, struct{}{})
}

func handleInstanceConfigs(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodPost) {
		return
	}
	id, ok := resourceID(writer, request, "instance")
	if !ok {
		return
	}
	opts, ok := decodeBody[linodego.InstanceConfigCreateOptions](writer, request)
	if !ok {
		return
	}
	if _, err := api.GetInstance(request.Context(), id); err != nil {
		writeError(writer, err)
		return
	}
	now := time.Now()
	config := linodego.InstanceConfig{
		Label:       opts.Label,
		Comments:    opts.Comments,
		Devices:     &opts.Devices,
		Helpers:     opts.Helpers,
		MemoryLimit: opts.MemoryLimit,
		Kernel:      opts.Kernel,
		RunLevel:    opts.RunLevel,
		VirtMode:    opts.VirtMode,
		Created:     &now,
		Updated:     &now,
	}
	if opts.RootDevice != nil {
		config.RootDevice = *opts.RootDevice
	}
	if opts.InitRD != 0 {
		config.InitRD = &opts.InitRD
	}
	created, err := api.Inject(config, fakelinode.WithInstance(id))
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, instanceConfigResponse{
		InstanceConfig: *created,
		Created:        apiTime(created.Created),
		Updated:        apiTime(created.Updated),
	})
}

func handleRegions(api *fakelinode.API, regionID string, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet) {
		return
	}
	page, pageSize, ok := listOptions(writer, request)
	if !ok {
		return
	}
	region, err := api.GetRegion(request.Context(), regionID)
	if err != nil {
		writeError(writer, err)
		return
	}
	regions, err := fakelinode.FilterRegions([]linodego.Region{*region}, request.Header.Get("X-Filter"))
	if err != nil {
		writeError(writer, err)
		return
	}
	writePage(writer, page, pageSize, regions)
}

func handleRegion(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet) {
		return
	}
	region, err := api.GetRegion(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, region)
}

func handleVolumes(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet:
		page, pageSize, ok := listOptions(writer, request)
		if !ok {
			return
		}
		volumes, err := api.ListVolumes(request.Context(), &linodego.ListOptions{Filter: request.Header.Get("X-Filter")})
		if err != nil {
			writeError(writer, err)
			return
		}
		result := make([]volumeResponse, 0, len(volumes))
		for _, volume := range volumes {
			result = append(result, responseVolume(volume))
		}
		writePage(writer, page, pageSize, result)
	case http.MethodPost:
		opts, ok := decodeBody[linodego.VolumeCreateOptions](writer, request)
		if !ok {
			return
		}
		volume, err := api.CreateVolume(request.Context(), opts)
		if err != nil {
			writeError(writer, err)
			return
		}
		writeJSON(writer, http.StatusOK, responseVolume(*volume))
	default:
		methodNotAllowed(writer, http.MethodGet, http.MethodPost)
	}
}

func handleVolume(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet, http.MethodPut, http.MethodDelete) {
		return
	}
	id, ok := volumeID(writer, request)
	if !ok {
		return
	}
	switch request.Method {
	case http.MethodGet:
		volume, err := api.GetVolume(request.Context(), id)
		if err != nil {
			writeError(writer, err)
			return
		}
		writeJSON(writer, http.StatusOK, responseVolume(*volume))
	case http.MethodPut:
		opts, ok := decodeBody[linodego.VolumeUpdateOptions](writer, request)
		if !ok {
			return
		}
		volume, err := api.UpdateVolume(request.Context(), id, opts)
		if err != nil {
			writeError(writer, err)
			return
		}
		writeJSON(writer, http.StatusOK, responseVolume(*volume))
	case http.MethodDelete:
		if err := api.DeleteVolume(request.Context(), id); err != nil {
			writeError(writer, err)
			return
		}
		writeJSON(writer, http.StatusOK, struct{}{})
	}
}

func handleVolumeResize(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodPost) {
		return
	}
	id, ok := volumeID(writer, request)
	if !ok {
		return
	}
	opts, ok := decodeBody[linodego.VolumeResizeOptions](writer, request)
	if !ok {
		return
	}
	if err := api.ResizeVolume(request.Context(), id, opts); err != nil {
		writeError(writer, err)
		return
	}
	volume, err := api.GetVolume(request.Context(), id)
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseVolume(*volume))
}

func handleVolumeAttach(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodPost) {
		return
	}
	id, ok := volumeID(writer, request)
	if !ok {
		return
	}
	opts, ok := decodeBody[linodego.VolumeAttachOptions](writer, request)
	if !ok {
		return
	}
	if opts.LinodeID <= 0 {
		writeAPIError(writer, http.StatusBadRequest, "Invalid instance ID")
		return
	}
	volume, err := api.AttachVolume(request.Context(), id, &opts)
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseVolume(*volume))
}

func handleUnsupported(writer http.ResponseWriter, _ *http.Request) {
	writeAPIError(writer, http.StatusNotFound, "Endpoint not implemented")
}

type instanceResponse struct {
	linodego.Instance
	Created *string `json:"created"`
	Updated *string `json:"updated"`
}

func responseInstance(instance linodego.Instance) instanceResponse {
	return instanceResponse{
		Instance: instance,
		Created:  apiTime(instance.Created),
		Updated:  apiTime(instance.Updated),
	}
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
	return volumeResponse{
		Volume:  volume,
		Created: apiTime(volume.Created),
		Updated: apiTime(volume.Updated),
	}
}

func apiTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	value := t.UTC().Format("2006-01-02T15:04:05")
	return &value
}

func volumeID(writer http.ResponseWriter, request *http.Request) (int, bool) {
	return resourceID(writer, request, "volume")
}

func resourceID(writer http.ResponseWriter, request *http.Request, resource string) (int, bool) {
	id, err := strconv.Atoi(request.PathValue("id"))
	if err != nil || id <= 0 {
		writeAPIError(writer, http.StatusBadRequest, "Invalid "+resource+" ID")
		return 0, false
	}
	return id, true
}

func decodeBody[T any](writer http.ResponseWriter, request *http.Request) (T, bool) {
	var zero T
	request.Body = http.MaxBytesReader(writer, request.Body, maxRequestBodySize)
	decoder := json.NewDecoder(request.Body)
	var value *T
	if err := decoder.Decode(&value); err != nil || value == nil {
		writeAPIError(writer, http.StatusBadRequest, "Expected a JSON object")
		return zero, false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeAPIError(writer, http.StatusBadRequest, "Expected a single JSON object")
		return zero, false
	}
	return *value, true
}

func listOptions(writer http.ResponseWriter, request *http.Request) (page, pageSize int, ok bool) {
	for key := range request.URL.Query() {
		if key != "page" && key != "page_size" {
			writeAPIError(writer, http.StatusBadRequest, "Unsupported query parameter: "+key)
			return 0, 0, false
		}
	}
	page, pageSize = 1, 100
	for _, option := range []struct {
		name   string
		target *int
	}{{"page", &page}, {"page_size", &pageSize}} {
		if raw, exists := request.URL.Query()[option.name]; exists {
			if len(raw) != 1 {
				writeAPIError(writer, http.StatusBadRequest, "Invalid "+option.name)
				return 0, 0, false
			}
			value, err := strconv.Atoi(raw[0])
			if err != nil || value < 1 || (option.name == "page_size" && (value < minPageSize || value > maxPageSize)) {
				writeAPIError(writer, http.StatusBadRequest, "Invalid "+option.name)
				return 0, 0, false
			}
			*option.target = value
		}
	}
	return page, pageSize, true
}

func writePage[T any](writer http.ResponseWriter, page, pageSize int, values []T) {
	pages := (len(values) + pageSize - 1) / pageSize
	start := len(values)
	if page <= pages {
		start = (page - 1) * pageSize
	}
	end := min(start+pageSize, len(values))
	writeJSON(writer, http.StatusOK, struct {
		Data    []T `json:"data"`
		Page    int `json:"page"`
		Pages   int `json:"pages"`
		Results int `json:"results"`
	}{
		values[start:end],
		page,
		pages,
		len(values),
	})
}

func allowMethod(writer http.ResponseWriter, request *http.Request, methods ...string) bool {
	if slices.Contains(methods, request.Method) {
		return true
	}
	methodNotAllowed(writer, methods...)
	return false
}

func methodNotAllowed(writer http.ResponseWriter, methods ...string) {
	for _, method := range methods {
		writer.Header().Add("Allow", method)
	}
	writeAPIError(writer, http.StatusMethodNotAllowed, "Method not allowed")
}

func writeError(writer http.ResponseWriter, err error) {
	var apiErr *linodego.Error
	if errors.As(err, &apiErr) && apiErr.Code >= 400 && apiErr.Code <= 599 {
		writeAPIError(writer, apiErr.Code, apiErr.Message)
		return
	}
	log.Printf("fake API error: %v", err)
	writeAPIError(writer, http.StatusInternalServerError, "Internal server error")
}

func writeAPIError(writer http.ResponseWriter, status int, reason string) {
	writeJSON(writer, status, linodego.APIError{Errors: []linodego.APIErrorReason{{Reason: reason}}})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		log.Printf("encoding HTTP response: %v", err)
		http.Error(writer, "Internal server error", http.StatusInternalServerError)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if _, err := fmt.Fprintln(writer, string(data)); err != nil {
		log.Printf("writing HTTP response: %v", err)
	}
}

func handleInstanceVolumes(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet) {
		return
	}
	id, ok := resourceID(writer, request, "instance")
	if !ok {
		return
	}
	page, pageSize, ok := listOptions(writer, request)
	if !ok {
		return
	}
	volumes, err := api.ListInstanceVolumes(request.Context(), id, &linodego.ListOptions{Filter: request.Header.Get("X-Filter")})
	if err != nil {
		writeError(writer, err)
		return
	}
	result := make([]volumeResponse, 0, len(volumes))
	for _, volume := range volumes {
		result = append(result, responseVolume(volume))
	}
	writePage(writer, page, pageSize, result)
}

func handleInstanceDisks(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodGet) {
		return
	}
	id, ok := resourceID(writer, request, "instance")
	if !ok {
		return
	}
	page, pageSize, ok := listOptions(writer, request)
	if !ok {
		return
	}
	disks, err := api.ListInstanceDisks(request.Context(), id, &linodego.ListOptions{Filter: request.Header.Get("X-Filter")})
	if err != nil {
		writeError(writer, err)
		return
	}
	type diskResponse struct {
		linodego.InstanceDisk
		Created *string `json:"created"`
		Updated *string `json:"updated"`
	}
	result := make([]diskResponse, 0, len(disks))
	for _, disk := range disks {
		result = append(result, diskResponse{
			InstanceDisk: disk,
			Created:      apiTime(disk.Created),
			Updated:      apiTime(disk.Updated),
		})
	}
	writePage(writer, page, pageSize, result)
}

func handleVolumeDetach(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodPost) {
		return
	}
	id, ok := volumeID(writer, request)
	if !ok {
		return
	}
	if err := api.DetachVolume(request.Context(), id); err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, struct{}{})
}

func handleVolumeClone(api *fakelinode.API, writer http.ResponseWriter, request *http.Request) {
	if !allowMethod(writer, request, http.MethodPost) {
		return
	}
	id, ok := volumeID(writer, request)
	if !ok {
		return
	}
	opts, ok := decodeBody[linodego.VolumeCloneOptions](writer, request)
	if !ok {
		return
	}
	volume, err := api.CloneVolume(request.Context(), id, opts)
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseVolume(*volume))
}
