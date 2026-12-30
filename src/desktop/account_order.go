package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"

	"github.com/jinhuang712/tokenbit/src/pages"
)

const (
	accountOrderFile      = "account_order.json"
	accountOrderFileLimit = 64 << 10
	accountOrderFilePerm  = 0o600
	accountOrderNonce     = 8
)

var errAccountOrderTooLong = errors.New("the order of the accounts is too long to keep")

// savedAccountOrder is what the file of the order holds. It is apart from the
// preferences, which the command line shares and the index watches.
type savedAccountOrder struct {
	Accounts []pages.AccountKey `json:"accounts"`
}

// readAccountOrder is the order of the accounts that the user chose last. A file
// that is missing or damaged stands for the default one.
func readAccountOrder(dir string) []pages.AccountKey {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(accountOrderFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > accountOrderFileLimit {
		return nil
	}
	data, err := root.ReadFile(accountOrderFile)
	if err != nil {
		return nil
	}
	var saved savedAccountOrder
	if json.Unmarshal(data, &saved) != nil {
		return nil
	}
	return pages.CleanAccountKeys(saved.Accounts)
}

// saveAccountOrder replaces the file of the order as a whole. An empty one is the
// default order. Like the zoom, it does not wait until the disk has it.
func saveAccountOrder(dir string, order []pages.AccountKey) error {
	saved := savedAccountOrder{Accounts: pages.CleanAccountKeys(order)}
	if saved.Accounts == nil {
		saved.Accounts = []pages.AccountKey{} // a list in the file too
	}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > accountOrderFileLimit {
		return errAccountOrderTooLong // it would not be read again
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	var nonce [accountOrderNonce]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	name := ".account-order-" + hex.EncodeToString(nonce[:])
	tmp, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, accountOrderFilePerm)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(name) }() // it is gone once it was renamed
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return root.Rename(name, accountOrderFile)
}

// newAccountOrder is the order that the window and the panel share.
func newAccountOrder(dir string) *pages.AccountOrder {
	return pages.NewAccountOrder(readAccountOrder(dir), func(order []pages.AccountKey) error { return saveAccountOrder(dir, order) })
}
