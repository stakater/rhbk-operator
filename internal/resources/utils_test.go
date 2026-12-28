package resources

import (
	"bytes"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestEscapeString(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:    "simple password",
			input:   "password123",
			want:    `password123`,
			wantErr: false,
		},
		{
			name:    "password with quotes",
			input:   `pass"word`,
			want:    `pass\"word`,
			wantErr: false,
		},
		{
			name:    "password with backslash",
			input:   `pass\word`,
			want:    `pass\\word`,
			wantErr: false,
		},
		{
			name: "password with newline",
			input: `pass
word`,
			want:    `pass\nword`,
			wantErr: false,
		},
		{
			name:    "password with special chars",
			input:   `P@ssw0rd!@#$%^&*()`,
			want:    `P@ssw0rd!@#$%^\u0026*()`,
			wantErr: false,
		},
		{
			name:    "password with windows line ending",
			input:   "pass\r\nword",
			want:    `pass\r\nword`,
			wantErr: false,
		},
		{
			name:    "complex password",
			input:   `P@ssw0rd!"#$%&'()*+,-./:;<=>?@[\]^_{|}~`,
			want:    "P@ssw0rd!\\\"#$%\\u0026'()*+,-./:;\\u003c=\\u003e?@[\\\\]^_{|}~",
			wantErr: false,
		},
		{
			name:    "pem certificate format",
			input:   "-----BEGIN CERTIFICATE-----\nMIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAwDQYJKoZIhvcNAQELBQAw\nTzELMAkGA1UEBhMCVVMxKTAnBgNVBAoTIEludGVybmV0IFNlY3VyaXR5IFJlc2Vh\ncmNoIEdyb3VwMRUwEwYDVQQDEwxJU1JHIFJvb3QgWDEwHhcNMTUwNjA0MTEwNDM4\nWhcNMzUwNjA0MTEwNDM4WjBPMQswCQYDVQQGEwJVUzEpMCcGA1UEChMgSW50ZXJu\nZXQgU2VjdXJpdHkgUmVzZWFyY2ggR3JvdXAxFTATBgNVBAMTDElTUkcgUm9vdCBY\nMTCCAiIwDQYJKoZIhvcNAQEBBQADggIPADCCAgoCggIBAK3oJHP0FDfzm54rVygc\nh77ct984kIxuPOZXoHj3dcKi/v1q1HpWi7i56j3j6KR1xjvn7p9aCWcRxPFhXFqM\n47OhiDijXa+sRporq0Wgx//hkuSzWHznYy2h2k7RkZinljCu2XnUlpfMk6Wcti8p\nDePeaa2it5u7GiNmwUjr0t6U14UoX6Hn4OBUBarjQ6/btjcaJiVKiH94jHg9zd2s\n-----END CERTIFICATE-----",
			want:    "-----BEGIN CERTIFICATE-----\nMIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAwDQYJKoZIhvcNAQELBQAw\nTzELMAkGA1UEBhMCVVMxKTAnBgNVBAoTIEludGVybmV0IFNlY3VyaXR5IFJlc2Vh\ncmNoIEdyb3VwMRUwEwYDVQQDEwxJU1JHIFJvb3QgWDEwHhcNMTUwNjA0MTEwNDM4\nWhcNMzUwNjA0MTEwNDM4WjBPMQswCQYDVQQGEwJVUzEpMCcGA1UEChMgSW50ZXJu\nZXQgU2VjdXJpdHkgUmVzZWFyY2ggR3JvdXAxFTATBgNVBAMTDElTUkcgUm9vdCBY\nMTCCAiIwDQYJKoZIhvcNAQEBBQADggIPADCCAgoCggIBAK3oJHP0FDfzm54rVygc\nh77ct984kIxuPOZXoHj3dcKi/v1q1HpWi7i56j3j6KR1xjvn7p9aCWcRxPFhXFqM\n47OhiDijXa+sRporq0Wgx//hkuSzWHznYy2h2k7RkZinljCu2XnUlpfMk6Wcti8p\nDePeaa2it5u7GiNmwUjr0t6U14UoX6Hn4OBUBarjQ6/btjcaJiVKiH94jHg9zd2s\n-----END CERTIFICATE-----",
			wantErr: false,
		},
		{
			name:    "pem certificate format with windows line endings",
			input:   "-----BEGIN CERTIFICATE-----\r\nMIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAwDQYJKoZIhvcNAQELBQAw\r\nTzELMAkGA1UEBhMCVVMxKTAnBgNVBAoTIEludGVybmV0IFNlY3VyaXR5IFJlc2Vh\r\ncmNoIEdyb3VwMRUwEwYDVQQDEwxJU1JHIFJvb3QgWDEwHhcNMTUwNjA0MTEwNDM4\r\nWhcNMzUwNjA0MTEwNDM4WjBPMQswCQYDVQQGEwJVUzEpMCcGA1UEChMgSW50ZXJu\r\nZXQgU2VjdXJpdHkgUmVzZWFyY2ggR3JvdXAxFTATBgNVBAMTDElTUkcgUm9vdCBY\r\nMTCCAiIwDQYJKoZIhvcNAQEBBQADggIPADCCAgoCggIBAK3oJHP0FDfzm54rVygc\r\nh77ct984kIxuPOZXoHj3dcKi/v1q1HpWi7i56j3j6KR1xjvn7p9aCWcRxPFhXFqM\r\n47OhiDijXa+sRporq0Wgx//hkuSzWHznYy2h2k7RkZinljCu2XnUlpfMk6Wcti8p\r\nDePeaa2it5u7GiNmwUjr0t6U14UoX6Hn4OBUBarjQ6/btjcaJiVKiH94jHg9zd2s\r\n-----END CERTIFICATE-----",
			want:    "-----BEGIN CERTIFICATE-----\r\nMIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAwDQYJKoZIhvcNAQELBQAw\r\nTzELMAkGA1UEBhMCVVMxKTAnBgNVBAoTIEludGVybmV0IFNlY3VyaXR5IFJlc2Vh\r\ncmNoIEdyb3VwMRUwEwYDVQQDEwxJU1JHIFJvb3QgWDEwHhcNMTUwNjA0MTEwNDM4\r\nWhcNMzUwNjA0MTEwNDM4WjBPMQswCQYDVQQGEwJVUzEpMCcGA1UEChMgSW50ZXJu\r\nZXQgU2VjdXJpdHkgUmVzZWFyY2ggR3JvdXAxFTATBgNVBAMTDElTUkcgUm9vdCBY\r\nMTCCAiIwDQYJKoZIhvcNAQEBBQADggIPADCCAgoCggIBAK3oJHP0FDfzm54rVygc\r\nh77ct984kIxuPOZXoHj3dcKi/v1q1HpWi7i56j3j6KR1xjvn7p9aCWcRxPFhXFqM\r\n47OhiDijXa+sRporq0Wgx//hkuSzWHznYy2h2k7RkZinljCu2XnUlpfMk6Wcti8p\r\nDePeaa2it5u7GiNmwUjr0t6U14UoX6Hn4OBUBarjQ6/btjcaJiVKiH94jHg9zd2s\r\n-----END CERTIFICATE-----",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EscapeString(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("EscapeString() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			gotBytes := []byte(got)
			wantBytes := []byte(tt.want)
			if !bytes.Equal(gotBytes, wantBytes) {
				t.Errorf("EscapeString() bytes = %v, want %v", gotBytes, wantBytes)
				t.Logf("Got string: %q", got)
				t.Logf("Want string: %q", tt.want)
			}
		})
	}
}

func TestIsStatefulSetReady(t *testing.T) {
	one, two := &[]int32{1}[0], &[]int32{2}[0]
	// Columns: spec.replicas, metadata.generation, then status
	// observedGeneration, replicas, readyReplicas and updatedReplicas.
	tests := []struct {
		name                     string
		desired                  *int32
		generation, observed     int64
		replicas, ready, updated int32
		want                     bool
	}{
		{"just created, no status yet", one, 1, 0, 0, 0, 0, false},
		{"every pod ready on the current spec", one, 1, 1, 1, 1, 1, true},
		{"spec changed, not yet observed", one, 2, 1, 1, 1, 1, false},
		{"pod stuck in ContainerCreating", one, 1, 1, 1, 0, 1, false},
		{"rollout half done", two, 2, 2, 2, 2, 1, false},
		{"scale-up pending", two, 2, 2, 1, 1, 1, false},
		{"replicas unset means one, so no pod is not ready", nil, 1, 1, 0, 0, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sts := &appsv1.StatefulSet{
				ObjectMeta: metav1.ObjectMeta{Generation: tt.generation},
				Spec:       appsv1.StatefulSetSpec{Replicas: tt.desired},
				Status: appsv1.StatefulSetStatus{
					ObservedGeneration: tt.observed,
					Replicas:           tt.replicas,
					ReadyReplicas:      tt.ready,
					UpdatedReplicas:    tt.updated,
				},
			}
			if got := IsStatefulSetReady(sts); got != tt.want {
				t.Errorf("IsStatefulSetReady() = %v, want %v", got, tt.want)
			}
		})
	}

	if IsStatefulSetReady(nil) {
		t.Error("IsStatefulSetReady(nil) = true, want false")
	}
}
