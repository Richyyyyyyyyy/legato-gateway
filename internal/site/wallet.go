package site

import (
	"context"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
)

// Wallet is an explicitly shared pool of standalone test credits.
// Membership grants no access to another Key's requests or policies.
type Wallet struct {
	ID          string `json:"id"`
	Credits     int64  `json:"opening_credits"`
	Concurrency int    `json:"concurrency"`
}

func (r *Runtime) configureWallets(wallets []Wallet) error {
	r.Wallets = make(map[string]Wallet, len(wallets))
	for _, w := range wallets {
		if !contract.ID(w.ID) || r.Wallets[w.ID].ID != "" || w.Credits < 0 || w.Credits > ledger.MaxCredits || w.Concurrency < 1 || w.Concurrency > 1024 {
			return fmt.Errorf("invalid or repeated standalone wallet %q", w.ID)
		}
		r.Wallets[w.ID] = w
	}
	return nil
}

func (r *Runtime) checkWallet(k Key) error {
	if k.Wallet == "" {
		return nil
	}
	if k.Mode != Standalone || k.Credits != 0 {
		return errors.New("a shared wallet requires a standalone Key without opening credits")
	}
	if _, ok := r.Wallets[string(k.Wallet)]; !ok {
		return errors.New("unknown shared wallet")
	}
	return nil
}

func (k Key) WalletID() string {
	if k.Wallet != "" {
		return ledger.SharedWalletID(string(k.Wallet))
	}
	return k.ID
}

// Apply serializes all changes to membership. Record a Key's original
// assignment permanently, including after the Key disappears from the file.
func (r *Runtime) publishWallets(ctx context.Context, tx pgx.Tx) error {
	if r.Managed {
		return nil
	}
	for _, w := range r.Wallets {
		if err := ledger.Initialize(ctx, tx, ledger.SharedWalletID(w.ID), w.Credits); err != nil {
			return err
		}
	}
	keys := make([]string, 0, len(r.Keys))
	shared := make([]string, 0, len(r.Keys))
	for _, k := range r.Keys {
		wallet := ""
		if k.Wallet != "" {
			wallet = k.WalletID()
		} else if k.Mode == Standalone {
			if err := ledger.Initialize(ctx, tx, k.ID, k.Credits); err != nil {
				return err
			}
		}
		keys = append(keys, k.ID)
		shared = append(shared, wallet)
	}
	_, err := tx.Exec(ctx, `INSERT INTO key_wallets(key_id,shared_wallet)
	  SELECT k, nullif(w,'') FROM unnest($1::text[],$2::text[]) AS members(k,w)
	  ON CONFLICT (key_id) DO NOTHING`, keys, shared)
	if err != nil {
		return err
	}
	var changed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(
	  SELECT 1 FROM unnest($1::text[],$2::text[]) AS members(k,w)
	  LEFT JOIN key_wallets b ON b.key_id=k
	  WHERE b.key_id IS NULL OR b.shared_wallet IS DISTINCT FROM nullif(w,'')
	)`, keys, shared).Scan(&changed)
	if err == nil && changed {
		return errors.New("an existing Key cannot change shared wallet membership")
	}
	return err
}
