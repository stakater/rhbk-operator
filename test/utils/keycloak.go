package utils

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	"github.com/Nerzal/gocloak/v12"
)

type Keycloak struct {
	url      string
	username string
	password string
	kcClient *gocloak.GoCloak
}

func NewKeycloak(url string, username string, password string) *Keycloak {
	client := gocloak.NewClient(url)
	client.RestyClient().SetTLSClientConfig(&tls.Config{InsecureSkipVerify: true})
	return &Keycloak{
		url:      url,
		username: username,
		password: password,
		kcClient: client,
	}
}

func (k *Keycloak) AdminLogin(realm string) (*gocloak.JWT, error) {
	return k.kcClient.LoginAdmin(context.Background(), k.username, k.password, realm)
}

func (k *Keycloak) GetRealm(realm string) (*gocloak.RealmRepresentation, error) {
	token, err := k.AdminLogin("master")
	if err != nil {
		return nil, err
	}

	return k.kcClient.GetRealm(context.Background(), token.AccessToken, realm)
}

func (k *Keycloak) CreateUser(realm string, username string) error {
	token, err := k.AdminLogin("master")
	if err != nil {
		return err
	}

	_, err = k.kcClient.CreateUser(context.Background(), token.AccessToken, realm, gocloak.User{Username: &username})
	return err
}

func (k *Keycloak) HasUser(realm string, username string) (bool, error) {
	token, err := k.AdminLogin("master")
	if err != nil {
		return false, err
	}

	users, err := k.kcClient.GetUsers(context.Background(), token.AccessToken, realm,
		gocloak.GetUsersParams{Username: &username, Exact: gocloak.BoolP(true)})
	return len(users) > 0, err
}

// IsNotFound reports whether Keycloak answered 404.
func IsNotFound(err error) bool {
	var apiErr *gocloak.APIError
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound
}
