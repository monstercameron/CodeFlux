//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"log"
	"syscall/js"
	"time"

	"codeflux.dev/codeflux/internal/runmonitortransport"
	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const pollInterval = 750 * time.Millisecond

type selectionChange struct {
	requested string
	previous  string
}

type followChange struct {
	enabled  bool
	previous bool
}

var (
	changeListener js.Func
	toggleListener js.Func
)

func main() {
	go follow()
	select {}
}

func follow() {
	ctx := context.Background()
	connection, err := grpctunnel.DialContext(
		ctx,
		"/grpc",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpctunnel.WithReconnectPolicy(grpctunnel.ReconnectConfig{
			InitialDelay: 250 * time.Millisecond, MaxDelay: 5 * time.Second,
			Multiplier: 1.7, Jitter: 0.2, MinConnectTimeout: 2 * time.Second,
		}),
	)
	if err != nil {
		setConnectionState("failed")
		log.Printf("run monitor bridge: %v", err)
		return
	}
	defer connection.Close()

	revision := uint64(0)
	selections := make(chan selectionChange, 1)
	follows := make(chan followChange, 1)
	installControlListener(selections, follows)
	revision = pollSnapshot(ctx, connection, revision)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case selection := <-selections:
			setRunControlsDisabled(true)
			setConnectionState("switching")
			requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := connection.Invoke(requestCtx, runmonitortransport.SelectMethodName,
				wrapperspb.String(selection.requested), new(emptypb.Empty))
			cancel()
			if err != nil {
				setConnectionState("selection-error")
				setSelectorValue(selection.previous)
				log.Printf("select retained run: %v", err)
			} else {
				revision = pollSnapshot(ctx, connection, revision)
			}
			setRunControlsDisabled(false)
		case follow := <-follows:
			setRunControlsDisabled(true)
			setConnectionState("switching")
			requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := connection.Invoke(requestCtx, runmonitortransport.FollowMethodName,
				wrapperspb.Bool(follow.enabled), new(emptypb.Empty))
			cancel()
			if err != nil {
				setConnectionState("follow-error")
				setFollowChecked(follow.previous)
				log.Printf("set follow latest: %v", err)
			} else {
				revision = pollSnapshot(ctx, connection, revision)
			}
			setRunControlsDisabled(false)
		case <-ticker.C:
			revision = pollSnapshot(ctx, connection, revision)
		}
	}
}

func pollSnapshot(ctx context.Context, connection grpc.ClientConnInterface, revision uint64) uint64 {
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response := new(wrapperspb.BytesValue)
	if err := connection.Invoke(requestCtx, runmonitortransport.SnapshotMethodName,
		wrapperspb.UInt64(revision), response); err != nil {
		setConnectionState("retrying")
		return revision
	}
	if len(response.GetValue()) == 0 {
		setConnectionState("live")
		return revision
	}
	var snapshot runmonitortransport.Snapshot
	if err := json.Unmarshal(response.GetValue(), &snapshot); err != nil {
		setConnectionState("invalid-snapshot")
		log.Printf("decode run monitor snapshot: %v", err)
		return revision
	}
	if snapshot.Revision > revision {
		applySnapshot(snapshot)
		revision = snapshot.Revision
	}
	setConnectionState("live")
	return revision
}

func installControlListener(selections chan selectionChange, follows chan followChange) {
	document := js.Global().Get("document")
	restorePersistedDisclosureState(document)
	changeListener = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		target := args[0].Get("target")
		if !target.Truthy() {
			return nil
		}
		component := target.Get("dataset").Get("component").String()
		if component == "run-monitor-follow-latest" {
			change := followChange{enabled: target.Get("checked").Bool(), previous: !target.Get("checked").Bool()}
			offerLatestFollow(follows, change)
			return nil
		}
		if component != "run-monitor-artifact-selector" {
			return nil
		}
		previous := ""
		selectedAttribute := target.Call("querySelector", "option[selected]")
		if selectedAttribute.Truthy() {
			previous = selectedAttribute.Get("value").String()
		}
		change := selectionChange{requested: target.Get("value").String(), previous: previous}
		select {
		case selections <- change:
		default:
			select {
			case <-selections:
			default:
			}
			selections <- change
		}
		return nil
	})
	document.Call("addEventListener", "change", changeListener)
	toggleListener = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		target := args[0].Get("target")
		if !target.Truthy() || target.Get("tagName").String() != "DETAILS" {
			return nil
		}
		if key, ok := persistedDisclosureKey(target); ok {
			storeDisclosurePreference(key, target.Get("open").Bool())
		}
		return nil
	})
	// toggle does not bubble consistently across browser generations; capture
	// lets one listener observe both native disclosures without rebinding after
	// the server replaces a top-level region.
	document.Call("addEventListener", "toggle", toggleListener, true)
}

func offerLatestFollow(changes chan followChange, change followChange) {
	select {
	case changes <- change:
	default:
		select {
		case <-changes:
		default:
		}
		changes <- change
	}
}

func setRunControlsDisabled(disabled bool) {
	selector := js.Global().Get("document").Call("querySelector", `[data-component="run-monitor-artifact-selector"]`)
	if selector.Truthy() {
		selector.Set("disabled", disabled)
	}
	follow := js.Global().Get("document").Call("querySelector", `[data-component="run-monitor-follow-latest"]`)
	if follow.Truthy() {
		follow.Set("disabled", disabled)
	}
}

func setSelectorValue(value string) {
	selector := js.Global().Get("document").Call("querySelector", `[data-component="run-monitor-artifact-selector"]`)
	if selector.Truthy() {
		selector.Set("value", value)
	}
}

func setFollowChecked(checked bool) {
	follow := js.Global().Get("document").Call("querySelector", `[data-component="run-monitor-follow-latest"]`)
	if follow.Truthy() {
		follow.Set("checked", checked)
	}
}

func applySnapshot(snapshot runmonitortransport.Snapshot) {
	document := js.Global().Get("document")
	template := document.Call("createElement", "template")
	template.Set("innerHTML", snapshot.HTML)
	newRoot := template.Get("content").Call("querySelector", `[data-component="run-monitor"]`)
	oldRoot := document.Call("querySelector", `[data-component="run-monitor"]`)
	if !newRoot.Truthy() || !oldRoot.Truthy() {
		return
	}

	oldChildren := oldRoot.Get("children")
	newChildren := newRoot.Get("children")
	common := oldChildren.Get("length").Int()
	if count := newChildren.Get("length").Int(); count < common {
		common = count
	}
	for index := 0; index < common; index++ {
		oldChild := oldChildren.Index(index)
		newChild := newChildren.Index(index)
		if oldChild.Get("outerHTML").String() != newChild.Get("outerHTML").String() {
			replacement := newChild.Call("cloneNode", true)
			restoreDisclosureState(oldChild, replacement)
			oldChild.Call("replaceWith", replacement)
		}
	}
	for oldRoot.Get("children").Get("length").Int() > newChildren.Get("length").Int() {
		oldRoot.Get("lastElementChild").Call("remove")
	}
	for index := oldRoot.Get("children").Get("length").Int(); index < newChildren.Get("length").Int(); index++ {
		oldRoot.Call("appendChild", newChildren.Index(index).Call("cloneNode", true))
	}
	oldRoot.Set("className", newRoot.Get("className"))
	oldRoot.Get("dataset").Set("revision", snapshot.Revision)
	updateStyles(document, snapshot.Styles)
	restorePersistedDisclosureState(document)
	followTail(document)
}

const disclosureStoragePrefix = "codeflux.runmonitor.disclosure."

func persistedDisclosureKey(detail js.Value) (string, bool) {
	switch detail.Get("dataset").Get("persistKey").String() {
	case "pipeline":
		return disclosureStoragePrefix + "pipeline", true
	case "activity":
		return disclosureStoragePrefix + "activity", true
	default:
		return "", false
	}
}

func browserLocalStorage() (storage js.Value, ok bool) {
	defer func() {
		if recover() != nil {
			storage = js.Undefined()
			ok = false
		}
	}()
	storage = js.Global().Get("localStorage")
	return storage, storage.Truthy()
}

func storeDisclosurePreference(key string, open bool) {
	storage, ok := browserLocalStorage()
	if !ok {
		return
	}
	defer func() { _ = recover() }()
	value := "false"
	if open {
		value = "true"
	}
	storage.Call("setItem", key, value)
}

func restorePersistedDisclosureState(document js.Value) {
	storage, ok := browserLocalStorage()
	if !ok {
		return
	}
	details := document.Call("querySelectorAll", "details[data-persist-key]")
	for index := 0; index < details.Get("length").Int(); index++ {
		detail := details.Index(index)
		key, recognized := persistedDisclosureKey(detail)
		if !recognized {
			continue
		}
		value := func() (stored string) {
			defer func() { _ = recover() }()
			item := storage.Call("getItem", key)
			if item.Type() == js.TypeString {
				return item.String()
			}
			return ""
		}()
		if value == "true" || value == "false" {
			detail.Set("open", value == "true")
		}
	}
}

// restoreDisclosureState keeps a reader's expanded plan/source files steady
// while fresh source bytes replace the containing top-level region. New
// disclosures still use the server's default; only identities present in both
// versions inherit the reader's explicit open/closed choice.
func restoreDisclosureState(previous, replacement js.Value) {
	states := make(map[string]bool)
	oldDetails := previous.Call("querySelectorAll", "details[data-component]")
	for index := 0; index < oldDetails.Get("length").Int(); index++ {
		detail := oldDetails.Index(index)
		states[disclosureKey(detail)] = detail.Get("open").Bool()
	}
	newDetails := replacement.Call("querySelectorAll", "details[data-component]")
	for index := 0; index < newDetails.Get("length").Int(); index++ {
		detail := newDetails.Index(index)
		if open, ok := states[disclosureKey(detail)]; ok {
			detail.Set("open", open)
		}
	}
}

func disclosureKey(detail js.Value) string {
	dataset := detail.Get("dataset")
	component := dataset.Get("component").String()
	path := dataset.Get("path").String()
	ordinal := dataset.Get("ordinal").String()
	return component + "\x00" + path + "\x00" + ordinal
}

func updateStyles(document js.Value, serialized string) {
	if serialized == "" {
		return
	}
	template := document.Call("createElement", "template")
	template.Set("innerHTML", serialized)
	newStyle := template.Get("content").Call("querySelector", "style")
	if !newStyle.Truthy() {
		return
	}
	newStyle.Set("id", "run-monitor-styles")
	oldStyle := document.Call("querySelector", "#run-monitor-styles")
	if oldStyle.Truthy() {
		if oldStyle.Get("textContent").String() != newStyle.Get("textContent").String() {
			oldStyle.Call("replaceWith", newStyle.Call("cloneNode", true))
		}
		return
	}
	document.Get("head").Call("appendChild", newStyle.Call("cloneNode", true))
}

func followTail(document js.Value) {
	activity := document.Call("querySelector", `[data-component="run-monitor-activity-log"] [data-follow="tail"]`)
	if activity.Truthy() {
		activity.Set("scrollTop", activity.Get("scrollHeight"))
	}
}

func setConnectionState(state string) {
	body := js.Global().Get("document").Get("body")
	if body.Truthy() {
		body.Get("dataset").Set("monitorConnection", state)
	}
}
