package compose

import (
	"errors"
	"reflect"
	"testing"
)

const home = `
x-common: &common
  restart: unless-stopped
  volumes:
    - ./shared/${WHAT}:/shared
services:
  films:
    <<: *common
    image: example/films:${TAG:-latest}
    container_name: films-1
    ports: ["7878:7878", "127.0.0.1:9000-9002:80-82/tcp", "5353:53/udp", "80"]
  music:
    image: example/music
    ports:
      - target: 4533
        published: ${MUSIC_PORT}
      - target: 1
        published: "4540"
        protocol: tcp
    volumes:
      - type: bind
        source: ../music
        target: /music
      - type: volume
        source: cache
        target: /cache
      - named:/data
      - /srv/music/log:/log:ro
      - ~/lists:/lists
      - /var/run/docker.sock:/var/run/docker.sock
      - /anonymous
  tunnel:
    ports: ["127.0.0.1:8080:8080", "[::1]:8080:8080"]
  loader:
    network_mode: "service:tunnel"
  hub:
    network_mode: host
  price:
    image: cost$$5
`

func TestParse(t *testing.T) {
	got, err := Parse([]byte(home), []byte("# mine\nWHAT=\"all of it\"\nexport MUSIC_PORT=4533 # the usual\n"), "/opt/My Stack/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: "films", Container: "films-1", Image: "example/films:latest", Ports: []int{7878, 9000, 9001, 9002}, Folders: []string{"/opt/My Stack/shared/all of it"}},
		{Name: "hub", Container: "mystack-hub-1", Unlisted: true},
		{Name: "loader", Container: "mystack-loader-1"},
		{Name: "music", Container: "mystack-music-1", Image: "example/music", Ports: []int{4533, 4540}, Folders: []string{"/opt/music", "/srv/music/log", "~/lists"}},
		{Name: "price", Container: "mystack-price-1", Image: "cost$5", Unlisted: true},
		{Name: "tunnel", Container: "mystack-tunnel-1", Ports: []int{8080}, Behind: []string{"loader"}},
	}
	for i := range want {
		if i >= len(got) || !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("entry %d of\n%+v\nshould be\n%+v", i, got, want[i])
		}
	}
}

func TestParseOnWindows(t *testing.T) {
	const text = "name: Media\nservices:\n  films:\n    ports: ['[::1]:7878:7878']\n    volumes: ['.\\config:/config', 'D:/Films:/films', 'E:\\Logs:/logs:rw', '..\\..\\..\\up:/up']\n"
	got, err := Parse([]byte(text), nil, `C:\Stacks\one\docker-compose.yml`)
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{Name: "films", Container: "media-films-1", Ports: []int{7878}, Folders: []string{`C:\Stacks\one\config`, `D:\Films`, `E:\Logs`, `C:\up`}}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseRefuses(t *testing.T) {
	for _, text := range []string{"", "a: [", "services: 5", "listen: [a]", "just words"} {
		if _, err := Parse([]byte(text), nil, "/x.yaml"); err == nil {
			t.Errorf("%q was read", text)
		}
	}
	if _, err := Parse([]byte("volumes: {}"), nil, "/x.yaml"); !errors.Is(err, ErrNone) {
		t.Errorf("got %v", err)
	}
}

func TestBeside(t *testing.T) {
	for where, want := range map[string]string{"/a/b/c.yml": "/a/b/.env", "/c.yml": "/.env", `C:\a\c.yml`: `C:\a\.env`, `C:\c.yml`: `C:\.env`} {
		if got := Beside(where, ".env"); got != want {
			t.Errorf("beside %s is %s, want %s", where, got, want)
		}
	}
}
