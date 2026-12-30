// Command luchclock-admin sets one administrator password from standard input.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil { log.Fatal(err) }
	path := flag.String("file", filepath.Join(home,".local","share","luchclock","admins.json"),"private administrator file")
	user := flag.String("user","","administrator username")
	flag.Parse()
	if flag.NArg()!=0 || *user=="" { log.Fatal("select -user; supply password via stdin, without a trailing newline") }
	password, err:=io.ReadAll(io.LimitReader(os.Stdin,adminauth.MaxPassword+1))
	if err!=nil { log.Fatal(err) }
	if err:=adminauth.SetPassword(*path,*user,string(password));err!=nil { log.Fatal(err) }
	fmt.Println("Administrator saved. Restart LuchClock to revoke old sessions and apply changes.")
}
