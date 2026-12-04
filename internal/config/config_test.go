package config

import (
	"reflect"
	"testing"

	"github.com/spf13/viper"
)

func TestLoadTrustedProxiesFromEnvironment(t *testing.T) {
	viper.Reset()
	defer viper.Reset()
	t.Chdir(t.TempDir())
	t.Setenv("SERVER_TRUSTED_PROXIES", "127.0.0.1/32,::1/128,172.19.0.1/32")
	got := Load().Server.TrustedProxies
	want := []string{"127.0.0.1/32", "::1/128", "172.19.0.1/32"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("trusted proxies = %#v, want %#v", got, want)
	}
}
