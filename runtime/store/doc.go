// Package store saves Records: the contract a store keeps (Store, Records,
// Liveness, Lister and Definitions), the Writer that binds a Record to a
// Records, loading (Open, View), and the memory and file stores that ship. A
// Record is package record, which does not know where it is saved; this
// package imports it, never the reverse.
//
// To write an adapter, read these first: Records and Liveness (their docs list
// the rules adapters miss), record.Entry, record.Loaded, record.Header,
// record.Info, and InstanceRow with InstanceState, plus the errors ErrExists,
// ErrConflict and ErrExpired here and record.ErrNotFound. Prove the adapter
// with store/storetest. MemoryStore and FileStore are the ones that ship, each
// a Records and a Liveness. Writer, WriteStats and WithIdle are for hosts that
// run Sessions on many Instances (package host uses them, with the options it
// reaches through internal/hostlink); a program that runs one Session needs
// only a Record and a store to open it from.
package store
