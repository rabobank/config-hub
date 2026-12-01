package cfg

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gomatbase/csn"
	"github.com/gomatbase/go-log"
	"github.com/rabobank/config-hub/domain"
	"github.com/rabobank/credhub-client"
)

const DefaultCredhubSourcesReadTries = 3

var (
	Version  = "0.0.0"
	Commit   = "0000000"
	LogLevel = log.DEBUG

	DebugOutput = os.Getenv("DEBUG_OUTPUT")

	// credhub & uaaConfiguration configuration
	OpenIdUrl = os.Getenv("OPENID_URL")
	UaaUrl    = os.Getenv("UAA_URL")
	Client    = os.Getenv("CLIENT_ID")
	Secret    = os.Getenv("CLIENT_SECRET")

	// cf configuration
	CfUrl             = "https://api.cf.internal"
	ServiceInstanceId = os.Getenv("SERVICE_INSTANCE_ID")

	Port        = "8080"
	HttpTimeout = 5
	Sources     []domain.SourceConfig

	OneTimeToken *string
	BaseDir      string

	tries = DefaultCredhubSourcesReadTries
)

type CfApplication struct {
	ApplicationId   string   `json:"application_id"`
	ApplicationName string   `json:"application_name"`
	ApplicationUris []string `json:"application_uris"`
	CfApi           string   `json:"cf_api"`
	Limits          struct {
		Fds int `json:"fds"`
	} `json:"limits"`
	Name             string      `json:"name"`
	OrganizationId   string      `json:"organization_id"`
	OrganizationName string      `json:"organization_name"`
	SpaceId          string      `json:"space_id"`
	SpaceName        string      `json:"space_name"`
	Uris             []string    `json:"uris"`
	Users            interface{} `json:"users"`
}

func init() {
	if level, found := os.LookupEnv("LOG_LEVEL"); found {
		if severity := log.LevelSeverity(level); severity != log.UNKNOWN {
			LogLevel = severity
		}
	}
}

func Println(items ...any) {
	if len(DebugOutput) != 0 {
		f, _ := os.OpenFile(DebugOutput, os.O_RDWR|os.O_APPEND|os.O_CREATE, os.ModePerm)
		fmt.Fprintln(f, items...)
		f.Close()
	}
}

func FinishServerConfiguration() error {

	errors := csn.Errors()

	if port, found := os.LookupEnv("PORT"); found {
		Port = port
	}

	if configuredTriesStr, found := os.LookupEnv("CREDHUB_READ_TRIES"); found {
		configuredTries, e := strconv.Atoi(configuredTriesStr)
		if e != nil {
			fmt.Println("Error parsing CREDHUB_READ_TRIES environment variable:", e)
		} else if configuredTries > 1 {
			tries = configuredTries
		}
	}

	var e error
	BaseDir, e = filepath.Abs(path.Dir(os.Args[0]))
	if e != nil {
		errors.AddErrorMessage(fmt.Sprintf("Unable to assess base dir : %v", e))
	}

	if vcap, found := os.LookupEnv("VCAP_APPLICATION"); found {
		// running inside cf, get the cf url from the environment
		cfApplication := &CfApplication{}
		if e = json.Unmarshal([]byte(vcap), cfApplication); e != nil {
			errors.AddErrorMessage(fmt.Sprintf("Unable to parse VCAP_APPLICATION : %v", e))
		} else {
			CfUrl = cfApplication.CfApi
		}
	} else if CfUrl, found = os.LookupEnv("CF_URL"); !found {
		errors.AddErrorMessage("No CF_URL provided")
	}

	if credhubRef, found := os.LookupEnv("CREDHUB-REF"); found {
		Client, Secret, Sources, e = tryReadingCredhubCredentials(credhubRef)
		errors.Add(e)
	} else if sources, found := os.LookupEnv("CH_SOURCES"); found {
		if Sources, e = jsonToSources(sources); e != nil {
			errors.Add(e)
		}
	} else {
		errors.AddErrorMessage("No sources provided")
	}

	return errors.NilIfEmpty()
}

func tryReadingCredhubCredentials(ref string) (client string, secret string, sources []domain.SourceConfig, e error) {
	errors := csn.Errors()
	var credentials map[string]any
	for i := 0; i < tries; i++ {
		time.Sleep(time.Duration(i*5) * time.Second)
		credhubClient, _ := credhub.New(nil)
		if credentials, e = credhubClient.GetJsonByName(ref); e == nil {
			var isType bool
			if client, isType = credentials["uaa_client"].(string); !isType {
				errors.AddErrorMessage("uaa_client is not a string")
			}
			if secret, isType = credentials["uaa_secret"].(string); !isType {
				errors.AddErrorMessage("uaa_secret is not a string")
			}
			var sourcesStr string
			if sourcesStr, isType = credentials["sources"].(string); !isType {
				errors.AddErrorMessage("sources is not a string")
			} else if sources, e = jsonToSources(sourcesStr); e != nil {
				errors.Add(e)
			}
			return client, secret, sources, errors.NilIfEmpty()
		}
	}
	return client, secret, sources, fmt.Errorf("unable to retrieve credhub credentials from %s : %v", ref, e)
}

func jsonToSources(sources string) ([]domain.SourceConfig, error) {
	var propertiesArray []map[string]interface{}
	if e := json.Unmarshal([]byte(sources), &propertiesArray); e != nil {
		return nil, e
	}

	sourcesArray := make([]domain.SourceConfig, len(propertiesArray))
	errors := csn.Errors()

	for i, properties := range propertiesArray {
		if sourceType, found := properties["type"]; found {
			switch sourceType {
			case "credhub":
				credhubConfig := &domain.CredhubConfig{}
				if e := credhubConfig.FromMap(properties); e != nil {
					errors.Add(e)
				} else {
					sourcesArray[i] = credhubConfig
				}
			case "git":
				gitConfig := &domain.GitConfig{}
				if e := gitConfig.FromMap(properties); e != nil {
					errors.Add(e)
				} else {
					sourcesArray[i] = gitConfig
				}
			}
		} else {
			errors.AddErrorMessage(fmt.Sprintf("source without source type %v", properties))
		}
	}

	fmt.Println("sources :", sourcesArray)

	return sourcesArray, errors.NilIfEmpty()
}

func FinishCredentialsConfiguration() {
	if token := os.Getenv("CH_TOKEN"); len(token) != 0 {
		OneTimeToken = &token
	}
}
