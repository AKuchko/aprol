module aprol/backend

go 1.25.0

require (
	github.com/joho/godotenv v1.5.1
	github.com/russianinvestments/invest-api-go-sdk v1.40.1
	google.golang.org/grpc v1.79.3
	google.golang.org/protobuf v1.36.10
)

require (
	aprol/contracts/openapi v0.0.0
	github.com/swaggo/files/v2 v2.0.2
	golang.org/x/net v0.48.0 // indirect
	golang.org/x/sys v0.39.0 // indirect
	golang.org/x/text v0.32.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20251202230838-ff82c1b0f217 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20251202230838-ff82c1b0f217 // indirect
)

replace aprol/contracts/openapi => ../../contracts/openapi
