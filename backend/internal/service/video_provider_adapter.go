package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type videoProviderOperation string

const (
	videoOperationModels        videoProviderOperation = "models"
	videoOperationCapabilities  videoProviderOperation = "capabilities"
	videoOperationUpload        videoProviderOperation = "upload"
	videoOperationUploadContent videoProviderOperation = "upload_content"
	videoOperationCreate        videoProviderOperation = "create"
	videoOperationStatus        videoProviderOperation = "status"
	videoOperationCancel        videoProviderOperation = "cancel"
	videoOperationContent       videoProviderOperation = "content"
)

type videoProviderEndpoint struct {
	Method             string `json:"method"`
	Path               string `json:"path"`
	PreferRespondAsync bool   `json:"prefer_respond_async,omitempty"`
}

type VideoAdapterAuthConfig struct {
	Type   string `json:"type"`
	Header string `json:"header,omitempty"`
	Prefix string `json:"prefix,omitempty"`
}

type VideoAdapterEndpointsConfig struct {
	Models        videoProviderEndpoint `json:"models"`
	Capabilities  videoProviderEndpoint `json:"capabilities,omitempty"`
	Upload        videoProviderEndpoint `json:"upload,omitempty"`
	UploadContent videoProviderEndpoint `json:"upload_content,omitempty"`
	Create        videoProviderEndpoint `json:"create"`
	Status        videoProviderEndpoint `json:"status"`
	Cancel        videoProviderEndpoint `json:"cancel,omitempty"`
	Content       videoProviderEndpoint `json:"content,omitempty"`
}

type VideoAdapterResponseConfig struct {
	DataPath  string            `json:"data_path,omitempty"`
	Fields    map[string]string `json:"fields"`
	Defaults  map[string]any    `json:"defaults,omitempty"`
	StatusMap map[string]string `json:"status_map,omitempty"`
	ResultURL string            `json:"result_url,omitempty"`
}

// VideoJSONAdapterConfig is decoded only for existing job status, cancellation
// and result access. Keep obsolete fields opaque for old stored configurations.
type VideoJSONAdapterConfig struct {
	Version           int                         `json:"version"`
	Auth              VideoAdapterAuthConfig      `json:"auth"`
	StaticHeaders     map[string]string           `json:"static_headers,omitempty"`
	Endpoints         VideoAdapterEndpointsConfig `json:"endpoints"`
	Response          VideoAdapterResponseConfig  `json:"response"`
	CreateResponse    *VideoAdapterResponseConfig `json:"create_response,omitempty"`
	IdempotencyHeader json.RawMessage             `json:"idempotency_header,omitempty"`
	Request           json.RawMessage             `json:"request"`
	UploadResponse    json.RawMessage             `json:"upload_response,omitempty"`
	Models            json.RawMessage             `json:"models,omitempty"`
	Capabilities      json.RawMessage             `json:"capabilities,omitempty"`
	StaticModels      json.RawMessage             `json:"static_models,omitempty"`
}

type videoProviderAdapter interface {
	Protocol() string
	Endpoint(videoProviderOperation, string) (videoProviderEndpoint, bool)
	Authorize(*http.Request, string)
	StaticHeaders() map[string]string
	IdempotencyHeader() string
	RewriteCreate(*Account, []byte, string, string, int) ([]byte, error)
	DecodeJob([]byte) (map[string]any, error)
	DecodeModels([]byte) ([]map[string]any, error)
	DecodeCapabilities([]byte) (int, []map[string]any, error)
	DecodeUpload([]byte) (map[string]any, error)
	ResultURL([]byte) (string, bool)
}

type nativeVideoAdapter struct{ retiredVideoAdapter }

func (nativeVideoAdapter) Protocol() string { return XiaoVideoProtocolNative }
func (nativeVideoAdapter) Endpoint(operation videoProviderOperation, id string) (videoProviderEndpoint, bool) {
	switch operation {
	case videoOperationUploadContent:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/uploads/" + url.PathEscape(id) + "/content"}, true
	case videoOperationStatus:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/jobs/" + url.PathEscape(id)}, true
	case videoOperationCancel:
		return videoProviderEndpoint{Method: http.MethodDelete, Path: "/v1/videos/jobs/" + url.PathEscape(id)}, true
	case videoOperationContent:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/jobs/" + url.PathEscape(id) + "/content"}, true
	default:
		return videoProviderEndpoint{}, false
	}
}
func (nativeVideoAdapter) Authorize(req *http.Request, apiKey string) {
	req.Header.Set("Authorization", "Bearer "+apiKey)
}
func (nativeVideoAdapter) StaticHeaders() map[string]string { return nil }
func (nativeVideoAdapter) DecodeJob(raw []byte) (map[string]any, error) {
	return decodeVideoJSONObject(raw)
}
func (nativeVideoAdapter) ResultURL([]byte) (string, bool) { return "", false }

type openAISoraVideoAdapter struct{}

func (openAISoraVideoAdapter) Authorize(req *http.Request, apiKey string) {
	req.Header.Set("Authorization", "Bearer "+apiKey)
}
func (openAISoraVideoAdapter) StaticHeaders() map[string]string { return nil }
func (openAISoraVideoAdapter) IdempotencyHeader() string        { return "Idempotency-Key" }
func (openAISoraVideoAdapter) DecodeModels(raw []byte) ([]map[string]any, error) {
	return decodeVideoCollection(raw, "data", "id")
}
func (openAISoraVideoAdapter) DecodeCapabilities(raw []byte) (int, []map[string]any, error) {
	return decodeVideoCapabilityCollection(raw, "data", "id", "schema_version")
}
func (openAISoraVideoAdapter) DecodeUpload([]byte) (map[string]any, error) {
	return nil, ErrVideoUploadUnsupported
}
func (openAISoraVideoAdapter) Protocol() string { return XiaoVideoProtocolOpenAISora }
func (openAISoraVideoAdapter) Endpoint(operation videoProviderOperation, id string) (videoProviderEndpoint, bool) {
	switch operation {
	case videoOperationModels:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/models"}, true
	case videoOperationCapabilities:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/capabilities"}, true
	case videoOperationCreate:
		return videoProviderEndpoint{Method: http.MethodPost, Path: "/v1/videos"}, true
	case videoOperationStatus:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/" + url.PathEscape(id)}, true
	default:
		return videoProviderEndpoint{}, false
	}
}
func (openAISoraVideoAdapter) RewriteCreate(account *Account, body []byte, model, resolution string, duration int) ([]byte, error) {
	return rewriteOpenAISoraVideoRequest(account, body, model, resolution, duration)
}
func (openAISoraVideoAdapter) DecodeJob(raw []byte) (map[string]any, error) {
	upstream, err := decodeVideoJSONObject(raw)
	if err != nil {
		return nil, err
	}
	upstream["job_id"] = videoStringValue(upstream["id"])
	switch videoStringValue(upstream["status"]) {
	case "queued":
		upstream["status"] = "pending"
	case "in_progress":
		upstream["status"] = "running"
	case "completed", "failed":
	default:
		return nil, errors.New("invalid OpenAI/Sora video status")
	}
	upstream["duration"] = videoStringValue(upstream["seconds"])
	upstream["aspect_ratio"] = videoStringValue(upstream["size"])
	if metadata, ok := upstream["metadata"].(map[string]any); ok {
		upstream["resolution"] = videoStringValue(metadata["resolution"])
	}
	upstream["amount"] = "0"
	upstream["currency"] = "CREDITS"
	return upstream, nil
}
func (openAISoraVideoAdapter) ResultURL(raw []byte) (string, bool) {
	return safeVideoResultURL(jsonPathValueFromBytes(raw, "metadata.result_url"))
}

// Retired providers must never receive a new request, even from an old
// upload binding or a stale idempotency reservation. Their status and content
// endpoints remain available to finish and retrieve already dispatched jobs.
type retiredVideoAdapter struct{}

func (retiredVideoAdapter) IdempotencyHeader() string { return "" }
func (retiredVideoAdapter) RewriteCreate(*Account, []byte, string, string, int) ([]byte, error) {
	return nil, ErrVideoOptionUnsupported
}
func (retiredVideoAdapter) DecodeModels([]byte) ([]map[string]any, error) {
	return nil, ErrVideoOptionUnsupported
}
func (retiredVideoAdapter) DecodeCapabilities([]byte) (int, []map[string]any, error) {
	return 0, nil, ErrVideoOptionUnsupported
}
func (retiredVideoAdapter) DecodeUpload([]byte) (map[string]any, error) {
	return nil, ErrVideoOptionUnsupported
}

type ctmoaiVideoAdapter struct{ retiredVideoAdapter }

func (ctmoaiVideoAdapter) Protocol() string { return XiaoVideoProtocolCTMOAI }
func (ctmoaiVideoAdapter) Endpoint(operation videoProviderOperation, id string) (videoProviderEndpoint, bool) {
	switch operation {
	case videoOperationStatus:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/" + url.PathEscape(id)}, true
	case videoOperationContent:
		return videoProviderEndpoint{Method: http.MethodGet, Path: "/v1/videos/" + url.PathEscape(id) + "/content"}, true
	default:
		return videoProviderEndpoint{}, false
	}
}
func (ctmoaiVideoAdapter) Authorize(req *http.Request, apiKey string) {
	req.Header.Set("Authorization", "Bearer "+apiKey)
}
func (ctmoaiVideoAdapter) StaticHeaders() map[string]string { return nil }
func (ctmoaiVideoAdapter) DecodeJob(raw []byte) (map[string]any, error) {
	upstream, err := decodeVideoJSONObject(raw)
	if err != nil {
		return nil, err
	}
	jobID := videoStringValue(upstream["task_id"])
	if jobID == "" {
		jobID = videoStringValue(upstream["id"])
	}
	if jobID == "" {
		return nil, errors.New("CTMOAI response has no task id")
	}
	upstream["job_id"] = jobID
	status := strings.ToLower(strings.TrimSpace(videoStringValue(upstream["status"])))
	switch status {
	case "queued", "unknown", "pending":
		upstream["status"] = "pending"
	case "in_progress", "running", "processing":
		upstream["status"] = "running"
	case "completed", "succeeded", "success":
		upstream["status"] = "completed"
	case "failed", "error", "timeout", "timed_out", "expired":
		upstream["status"] = "failed"
	case "cancelled", "canceled":
		upstream["status"] = "canceled"
	default:
		return nil, fmt.Errorf("invalid CTMOAI video status %q", status)
	}
	if duration := videoStringValue(upstream["seconds"]); duration != "" {
		upstream["duration"] = duration
	}
	if ratio := videoStringValue(upstream["aspect_ratio"]); ratio != "" {
		upstream["aspect_ratio"] = ratio
	}
	upstream["amount"] = "0"
	upstream["currency"] = "CREDITS"
	return upstream, nil
}
func (ctmoaiVideoAdapter) ResultURL([]byte) (string, bool) { return "", false }

type customJSONVideoAdapter struct {
	retiredVideoAdapter
	config VideoJSONAdapterConfig
}

func (a customJSONVideoAdapter) Protocol() string { return XiaoVideoProtocolCustomJSON }
func (a customJSONVideoAdapter) Endpoint(operation videoProviderOperation, id string) (videoProviderEndpoint, bool) {
	var endpoint videoProviderEndpoint
	switch operation {
	case videoOperationUploadContent:
		endpoint = a.config.Endpoints.UploadContent
	case videoOperationStatus:
		endpoint = a.config.Endpoints.Status
	case videoOperationCancel:
		endpoint = a.config.Endpoints.Cancel
	case videoOperationContent:
		endpoint = a.config.Endpoints.Content
	}
	if strings.TrimSpace(endpoint.Path) == "" {
		return videoProviderEndpoint{}, false
	}
	endpoint.Method = strings.ToUpper(strings.TrimSpace(endpoint.Method))
	endpoint.Path = strings.ReplaceAll(endpoint.Path, "{job_id}", url.PathEscape(id))
	endpoint.Path = strings.ReplaceAll(endpoint.Path, "{media_id}", url.PathEscape(id))
	return endpoint, true
}
func (a customJSONVideoAdapter) Authorize(req *http.Request, apiKey string) {
	switch a.config.Auth.Type {
	case "none":
		return
	case "header":
		req.Header.Set(a.config.Auth.Header, a.config.Auth.Prefix+apiKey)
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}
func (a customJSONVideoAdapter) StaticHeaders() map[string]string { return a.config.StaticHeaders }
func (a customJSONVideoAdapter) DecodeJob(raw []byte) (map[string]any, error) {
	return normalizeVideoResponse(raw, a.config.Response)
}
func (a customJSONVideoAdapter) ResultURL(raw []byte) (string, bool) {
	if result, ok := videoResponseURL(raw, a.config.Response); ok {
		return result, true
	}
	if a.config.CreateResponse != nil {
		return videoResponseURL(raw, *a.config.CreateResponse)
	}
	return "", false
}

func videoResponseURL(raw []byte, config VideoAdapterResponseConfig) (string, bool) {
	path := strings.TrimSpace(config.ResultURL)
	if path == "" {
		path = strings.TrimSpace(config.Fields["result_url"])
	}
	if path == "" {
		return "", false
	}
	var root any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&root) != nil {
		return "", false
	}
	// Field mappings are relative to response.data_path, while an explicit
	// result_url path may be either provider-rooted or data-rooted. Trying the
	// data envelope first keeps both compact provider payloads and nested
	// response envelopes compatible without adding another protocol switch.
	data := root
	if config.DataPath != "" {
		if nested := jsonPathValue(root, config.DataPath); nested != nil {
			data = nested
		}
	}
	if value, ok := safeVideoResultURL(jsonPathValue(data, path)); ok {
		return value, true
	}
	return safeVideoResultURL(jsonPathValue(root, path))
}

func videoProviderAdapterForAccount(account *Account) (videoProviderAdapter, error) {
	protocol := XiaoVideoProtocolNative
	if account != nil {
		protocol = account.XiaoVideoProtocol()
	}
	switch protocol {
	case XiaoVideoProtocolNative:
		return nativeVideoAdapter{}, nil
	case XiaoVideoProtocolOpenAISora:
		return openAISoraVideoAdapter{}, nil
	case XiaoVideoProtocolCTMOAI:
		return ctmoaiVideoAdapter{}, nil
	case XiaoVideoProtocolCustomJSON:
		config, err := videoJSONAdapterConfig(account)
		if err != nil {
			return nil, err
		}
		return customJSONVideoAdapter{config: config}, nil
	default:
		return nil, fmt.Errorf("unsupported video protocol %q", protocol)
	}
}

func videoJSONAdapterConfig(account *Account) (VideoJSONAdapterConfig, error) {
	var config VideoJSONAdapterConfig
	if account == nil || account.Credentials == nil {
		return config, errors.New("video adapter configuration is required")
	}
	raw, exists := account.Credentials[XiaoVideoAdapterCredentialKey]
	if !exists {
		return config, errors.New("video_adapter is required")
	}
	encoded, err := json.Marshal(raw)
	if text, ok := raw.(string); ok {
		encoded = []byte(text)
	}
	if err != nil {
		return config, fmt.Errorf("encode video_adapter: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, fmt.Errorf("decode video_adapter: %w", err)
	}
	if err := validateVideoJSONAdapterConfig(config); err != nil {
		return config, err
	}
	return config, nil
}

func validateVideoJSONAdapterConfig(config VideoJSONAdapterConfig) error {
	if config.Version != 1 {
		return errors.New("video_adapter.version must be 1")
	}
	switch config.Auth.Type {
	case "bearer", "none":
	case "header":
		if !validVideoHeaderName(config.Auth.Header) {
			return errors.New("video_adapter.auth.header is invalid")
		}
	default:
		return errors.New("video_adapter.auth.type must be bearer, header, or none")
	}
	for name := range config.StaticHeaders {
		if !validVideoHeaderName(name) {
			return fmt.Errorf("video_adapter.static_headers contains invalid header %q", name)
		}
	}
	endpoints := map[videoProviderOperation]videoProviderEndpoint{
		videoOperationUploadContent: config.Endpoints.UploadContent,
		videoOperationStatus:        config.Endpoints.Status,
		videoOperationCancel:        config.Endpoints.Cancel, videoOperationContent: config.Endpoints.Content,
	}
	for operation, endpoint := range endpoints {
		required := operation == videoOperationStatus
		if strings.TrimSpace(endpoint.Path) == "" {
			if required {
				return fmt.Errorf("video_adapter.endpoints.%s is required", operation)
			}
			continue
		}
		if err := validateVideoAdapterEndpoint(operation, endpoint); err != nil {
			return err
		}
	}
	if config.Endpoints.Content.Path == "" && config.Response.ResultURL == "" && config.Response.Fields["result_url"] == "" {
		return errors.New("video_adapter requires a content endpoint or response.result_url")
	}
	for _, path := range []string{config.Response.DataPath, config.Response.ResultURL} {
		if path != "" && !validJSONPath(path) {
			return fmt.Errorf("video_adapter contains invalid JSON path %q", path)
		}
	}
	return nil
}

func validateVideoAdapterEndpoint(operation videoProviderOperation, endpoint videoProviderEndpoint) error {
	method := strings.ToUpper(strings.TrimSpace(endpoint.Method))
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return fmt.Errorf("video_adapter endpoint %s has an invalid method", operation)
	}
	parsed, err := url.Parse(strings.TrimSpace(endpoint.Path))
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Fragment != "" || !strings.HasPrefix(parsed.Path, "/") {
		return fmt.Errorf("video_adapter endpoint %s must use an absolute relative path", operation)
	}
	path := endpoint.Path
	allowedJobID := operation == videoOperationStatus || operation == videoOperationCancel || operation == videoOperationContent
	allowedMediaID := operation == videoOperationUploadContent
	if strings.Contains(path, "{job_id}") && !allowedJobID {
		return fmt.Errorf("video_adapter endpoint %s cannot use {job_id}", operation)
	}
	if strings.Contains(path, "{media_id}") && !allowedMediaID {
		return fmt.Errorf("video_adapter endpoint %s cannot use {media_id}", operation)
	}
	cleaned := strings.ReplaceAll(strings.ReplaceAll(path, "{job_id}", ""), "{media_id}", "")
	if strings.ContainsAny(cleaned, "{}") {
		return fmt.Errorf("video_adapter endpoint %s contains an unsupported placeholder", operation)
	}
	if allowedJobID && !strings.Contains(path, "{job_id}") {
		return fmt.Errorf("video_adapter endpoint %s requires {job_id}", operation)
	}
	if allowedMediaID && !strings.Contains(path, "{media_id}") {
		return fmt.Errorf("video_adapter endpoint %s requires {media_id}", operation)
	}
	return nil
}

func validVideoHeaderName(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && http.CanonicalHeaderKey(value) != "" && !strings.ContainsAny(value, "\r\n:")
}

func validJSONPath(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" || strings.HasPrefix(path, ".") || strings.HasSuffix(path, ".") {
		return false
	}
	for _, segment := range strings.Split(path, ".") {
		if segment == "" || strings.ContainsAny(segment, "[]{}\r\n") {
			return false
		}
	}
	return true
}

func decodeVideoJSONObject(raw []byte) (map[string]any, error) {
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

func decodeVideoCollection(raw []byte, itemsPath, idPath string) ([]map[string]any, error) {
	var root any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	items := root
	if strings.TrimSpace(itemsPath) != "" {
		items = jsonPathValue(root, itemsPath)
	}
	rawItems, ok := items.([]any)
	if !ok {
		return nil, errors.New("video adapter collection path is not an array")
	}
	result := make([]map[string]any, 0, len(rawItems))
	for _, rawItem := range rawItems {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		id := videoStringValue(jsonPathValue(item, idPath))
		if id == "" {
			continue
		}
		copy := make(map[string]any, len(item)+1)
		for key, value := range item {
			copy[key] = value
		}
		copy["id"] = id
		result = append(result, copy)
	}
	return result, nil
}

func decodeVideoCapabilityCollection(raw []byte, itemsPath, idPath, schemaPath string) (int, []map[string]any, error) {
	items, err := decodeVideoCollection(raw, itemsPath, idPath)
	if err != nil {
		return 0, nil, err
	}
	version := 1
	if schemaPath != "" {
		if parsed, parseErr := strconv.Atoi(videoStringValue(jsonPathValueFromBytes(raw, schemaPath))); parseErr == nil && parsed > 0 {
			version = parsed
		}
	}
	return version, items, nil
}

func normalizeVideoResponse(raw []byte, config VideoAdapterResponseConfig) (map[string]any, error) {
	var root any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	data := root
	if config.DataPath != "" {
		data = jsonPathValue(root, config.DataPath)
	}
	result := make(map[string]any, len(config.Fields)+len(config.Defaults))
	for key, value := range config.Defaults {
		result[key] = value
	}
	for canonical, path := range config.Fields {
		if value := jsonPathValue(data, path); value != nil {
			result[canonical] = value
		}
	}
	status := videoStringValue(result["status"])
	if mapped, ok := config.StatusMap[status]; ok {
		status = mapped
	} else if mapped, ok := config.StatusMap[strings.ToLower(status)]; ok {
		status = mapped
	}
	if status != "" {
		result["status"] = status
	}
	return result, nil
}

func jsonPathValueFromBytes(raw []byte, path string) any {
	var root any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&root) != nil {
		return nil
	}
	return jsonPathValue(root, path)
}

func jsonPathValue(root any, path string) any {
	current := root
	for _, segment := range strings.Split(strings.TrimSpace(path), ".") {
		switch typed := current.(type) {
		case map[string]any:
			current = typed[segment]
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return nil
			}
			current = typed[index]
		default:
			return nil
		}
	}
	return current
}

func safeVideoResultURL(value any) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(videoStringValue(value)))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	return parsed.String(), true
}
