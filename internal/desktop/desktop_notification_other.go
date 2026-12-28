//go:build !linux

package desktop

type platformNotificationClient struct{}

func newPlatformNotificationClient(func(convID string)) *platformNotificationClient {
	return nil
}

func (*platformNotificationClient) Close() {}

func (*platformNotificationClient) Send(string, string, string, string) (bool, error) {
	return false, nil
}
