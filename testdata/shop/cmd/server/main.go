package main

import (
	"fmt"

	"example.com/shop/api"
	"example.com/shop/db"
)

func main() {
	srv := &api.Server{Store: db.New()}
	user, err := srv.HandleLogin("alice:1999999999")
	fmt.Println(user, err)
}
