package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

func pack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	p := fs.String("protocol", "", "protocol source file")
	c := fs.String("connector", "", "connector source file")
	out := fs.String("out", "", "new archive path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *p == "" || *c == "" || *out == "" || fs.NArg() != 0 {
		return errors.New("usage: legato pack -protocol FILE -connector FILE -out FILE")
	}
	var proto bundle.Protocol
	var conn bundle.Connector
	if err := readSection(*p, &proto); err != nil {
		return err
	}
	if err := readSection(*c, &conn); err != nil {
		return err
	}
	b, err := bundle.Pack(proto, conn)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(b)
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	fmt.Printf("%s  %s\n", contract.Digest(b), *out)
	return nil
}

func readSection(path string, value any) error {
	b, err := contract.File(path, bundle.MaxSize)
	if err != nil {
		return err
	}
	return contract.Decode(b, value)
}
