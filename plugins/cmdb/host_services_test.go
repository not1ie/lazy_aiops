package cmdb

import (
	"testing"
)

func TestParseHostServiceDiscoveryOutput(t *testing.T) {
	sample := `
SVC|0.0.0.0|80|1024|nginx|nginx: master process /usr/sbin/nginx
SVC|0.0.0.0|8080|2048|java|/usr/bin/java -Xmx2g -Dcatalina.base=/opt/tomcat-wechatSrv -jar bootstrap.jar
SVC|0.0.0.0|8090|2099|java|/usr/bin/java -jar order-api-1.0.jar --spring.application.name=order-api
SVC|127.0.0.1|6379|3001|redis-server|redis-server 127.0.0.1:6379
SVC|0.0.0.0|7788|900|sshd|/usr/sbin/sshd -D
DOCKER|web-frontend|nginx:1.25|0.0.0.0:8888->80/tcp|Up 3 days
PEER|2048|java|10.168.58.10:3306
PEER|900|sshd|27.115.117.30:51234
`
	svcs, peers := parseHostServiceDiscoveryOutput(sample)
	if len(svcs) != 5 {
		t.Fatalf("expected 5 discovered services (sshd filtered), got %d: %+v", len(svcs), svcs)
	}

	byPort := map[int]discoveredRawService{}
	for _, s := range svcs {
		byPort[s.Port] = s
	}
	if byPort[80].ServiceType != "gateway" || byPort[80].Name != "nginx" {
		t.Fatalf("unexpected port 80 service: %+v", byPort[80])
	}
	if byPort[8080].Name != "tomcat-wechatSrv" || byPort[8080].ServiceType != "service" {
		t.Fatalf("expected smart tomcat name tomcat-wechatSrv, got %+v", byPort[8080])
	}
	if byPort[8090].Name != "order-api" || byPort[8090].ServiceType != "service" {
		t.Fatalf("expected spring app name order-api, got %+v", byPort[8090])
	}
	if byPort[6379].ServiceType != "cache" {
		t.Fatalf("expected cache type for redis, got %+v", byPort[6379])
	}
	if byPort[8888].Name != "docker:web-frontend" || byPort[8888].Source != "docker" {
		t.Fatalf("expected docker service, got %+v", byPort[8888])
	}

	if len(peers) != 1 || peers[0].RemoteIP != "10.168.58.10" || peers[0].RemotePort != 3306 {
		t.Fatalf("expected 1 filtered peer (10.168.58.10:3306), got %+v", peers)
	}
}
