package api

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/browningluke/opnsense-go/pkg/errs"
)

// invalidGatewayMsg is the validation OPNsense returns when a gateway or
// gateway group reference is not (yet) in the list of valid gateways.
const invalidGatewayMsg = "Specify a valid gateway from the list matching the networks ip protocol."

// configd caches the output of `interface gateways list` for 20 seconds, so a
// just-created gateway or gateway group can be rejected as a reference for up
// to that long. set() retries that rejection gatewayRetries times, gatewayRetryWait
// apart. The last retry starts at least 25 s after the first attempt; a cache
// entry that was stale at the first attempt was filled before it and has
// expired within 20 s, and the margin covers slow requests. A real protocol
// mismatch yields the same message and so fails after the last retry.
// They are variables so tests can shrink them.
var (
	gatewayRetries   = 5
	gatewayRetryWait = 5 * time.Second
)

// Gateway-group member fields set no validation message, so a missing member
// gateway yields the generic list-field message. It is retryable only on these keys.
var (
	groupMemberKey    = regexp.MustCompile(`^gateway_group\.item[2-5]?$`)
	optionNotInListRe = regexp.MustCompile(`^Option \[.*\] not in list\.$`)
)

// retryableGatewayMsg reports whether msg, reported for field key, is the
// stale gateway-list rejection.
func retryableGatewayMsg(key, msg string) bool {
	return msg == invalidGatewayMsg || (groupMemberKey.MatchString(key) && optionNotInListRe.MatchString(msg))
}

// onlyInvalidGateway reports whether every validation message is a stale gateway-list rejection.
func onlyInvalidGateway(validations map[string]interface{}) bool {
	if len(validations) == 0 {
		return false
	}
	for k, v := range validations {
		switch m := v.(type) {
		case string:
			if !retryableGatewayMsg(k, m) {
				return false
			}
		case []interface{}:
			if len(m) == 0 {
				return false
			}
			for _, e := range m {
				if s, ok := e.(string); !ok || !retryableGatewayMsg(k, s) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func resourceWrap[K any](monad string, resource K) map[string]K {
	return map[string]K{
		monad: resource,
	}
}

func resourceUnwrap[K any](monad string, resource K, reqData map[string]json.RawMessage) error {
	wrapped, ok := reqData[monad]
	if !ok || len(wrapped) == 0 {
		// Upstream returned 200 but the response did not include the
		// configured monad — treat as not-found.
		return errs.NewNotFoundError()
	}

	if err := json.Unmarshal(wrapped, resource); err != nil {
		return err
	}

	return nil
}

func set[K any](c *Client, ctx context.Context, opts ReqOpts, resource *K, endpoint string) (string, error) {
	// Since the OPNsense controller has to be reconfigured after every change, locking the mutex prevents
	// the API from being written to while it's reconfiguring, which results in data loss.
	if err := GlobalMutexKV.Lock(clientMutexKey, ctx); err != nil {
		return "", err
	}
	defer GlobalMutexKV.Unlock(clientMutexKey, ctx)

	// Wrap resource
	wrapped := resourceWrap(opts.Monad, resource)

	// Make request to OPNsense, retrying while only the gateway-list race is reported
	var respJson *addResp
	for attempt := 0; ; attempt++ {
		respJson = &addResp{}
		err := c.doRequest(ctx, "POST", endpoint, wrapped, respJson)
		if err != nil {
			return "", err
		}
		if respJson.Result == "saved" {
			break
		}

		if attempt >= gatewayRetries || !onlyInvalidGateway(respJson.Validations) {
			return "", fmt.Errorf("resource not changed. result: %s. errors: %s", respJson.Result, respJson.Validations)
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("waiting to retry a stale gateway reference: %w", ctx.Err())
		case <-time.After(gatewayRetryWait):
		}
	}

	// Reconfigure (i.e. restart) the OPNsense service
	err := c.ReconfigureService(ctx, opts.ReconfigureEndpoint)
	if err != nil {
		return respJson.UUID, err
	}

	return respJson.UUID, nil
}

func get(c *Client, ctx context.Context, endpoint string) (map[string]json.RawMessage, error) {
	// Get generic data
	var reqData map[string]json.RawMessage

	// Make request to OPNsense
	err := c.doRequest(ctx, "GET", endpoint, nil, &reqData)

	// Handle request errors
	if err != nil {
		switch err.(type) {
		case *json.UnmarshalTypeError:
			// Handle unmarshal error (means ID is invalid, or was deleted upstream)
			return nil, errs.NewNotFoundError()
		}
		return nil, err
	}

	return reqData, err
}

func Add[K any](c *Client, ctx context.Context, opts ReqOpts, resource *K) (string, error) {
	return set(c, ctx, opts, resource, opts.AddEndpoint)
}

func Update[K any](c *Client, ctx context.Context, opts ReqOpts, resource *K, id string) error {
	_, err := set(c, ctx, opts, resource, fmt.Sprintf("%s/%s", opts.UpdateEndpoint, id))
	return err
}

func Get[K any](c *Client, ctx context.Context, opts ReqOpts, resource *K, id string) (*K, error) {
	// Get resource data
	reqData, err := get(c, ctx, fmt.Sprintf("%s/%s", opts.GetEndpoint, id))
	if err != nil {
		return nil, err
	}

	// Unwrap json
	err = resourceUnwrap(opts.Monad, resource, reqData)
	if err != nil {
		return nil, err
	}

	return resource, nil
}

func GetFilter[K any](c *Client, ctx context.Context, opts ReqOpts, resource *K, key string) (*K, error) {
	// Get resource data
	reqData, err := get(c, ctx, opts.GetEndpoint)
	if err != nil {
		return nil, err
	}

	// Find key in returned list
	for i, _ := range reqData {
		if i == key {
			if err := json.Unmarshal(reqData[i], resource); err != nil {
				return nil, err
			}
			return resource, nil
		}
	}

	// If loop exits without match, key doesn't exist in list
	return nil, errs.NewNotFoundError()
}

func GetAll[K any](c *Client, ctx context.Context, opts ReqOpts, resources []K) ([]K, error) {
	// Get resource data
	reqData, err := get(c, ctx, opts.GetEndpoint)
	if err != nil {
		return nil, err
	}

	// Find key in returned list
	for key := range reqData {
		r := new(K)
		if err := json.Unmarshal(reqData[key], r); err != nil {
			return nil, err
		}

		resources = append(resources, *r)
	}

	if len(resources) == 0 {
		// If no resources returned, exit with NotFound error
		return nil, errs.NewNotFoundError()
	}

	return resources, nil
}

func Delete(c *Client, ctx context.Context, opts ReqOpts, id string) error {
	// Since the OPNsense controller has to be reconfigured after every change, locking the mutex prevents
	// the API from being written to while it's reconfiguring, which results in data loss.
	if err := GlobalMutexKV.Lock(clientMutexKey, ctx); err != nil {
		return err
	}
	defer GlobalMutexKV.Unlock(clientMutexKey, ctx)

	respJson := &deleteResp{}
	err := c.doRequest(ctx, "POST", fmt.Sprintf("%s/%s", opts.DeleteEndpoint, id), nil, respJson)
	if err != nil {
		return err
	}

	// Validate that override was deleted
	if respJson.Result != "deleted" {
		return fmt.Errorf("resource not deleted. result: %s", respJson.Result)
	}

	// Reconfigure (i.e. restart) the OPNsense service
	err = c.ReconfigureService(ctx, opts.ReconfigureEndpoint)
	if err != nil {
		return err
	}

	return nil
}
