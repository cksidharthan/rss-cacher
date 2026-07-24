// Package healthz has logic for the /healthz endpoint
package healthz

import (
	"context"
)

type Response struct {
	Body ResponseBody
}

type ResponseBody struct {
	Healthy bool `json:"healthy"`
}

func (c *Controller) handle(_ context.Context, _ *struct{}) (*Response, error) {
	var response Response

	if c.pb != nil && c.pb.IsBootstrapped() {
		response.Body.Healthy = true
		return &response, nil
	}

	return &response, nil
}
