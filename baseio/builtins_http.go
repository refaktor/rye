//go:build !no_http
// +build !no_http

package baseio

// import "C"

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
	"github.com/gorilla/sessions"
)

/*

http-handle "/" fn { w req } { write w "Hello world!" }
ws-handle "/ws" fn { c } { forever { msg: receive c write c "GOT:" + msg }
http-serve ":9000"

new-server ":9000" |with {
	.handle "/" fn { w req } { write w "Hello world!" } ,
	.handle-ws "/ws" fn { c } { forever { msg: receive c write c "GOT:" + msg } } ,
	.serve
}

TODO -- integrate gowabs into this and implement their example first just as handle-ws ... no rye code executed
	if this all works with resetc exits multiple at the same time then implement the callFunction ... but we need to make a local programstate probably

*/

// getServerMux resolves the *http.ServeMux owned by a Go-server native object.
// It prevents falling back process-global DefaultServeMux: a wrong argument or
// non-mux handler returns an error instead of silently leaking routes. Part of improvemtns for karantan server
func getServerMux(ps *env.ProgramState, arg env.Object, name string) (*http.ServeMux, env.Object) {
	nat, ok := arg.(env.Native)
	if !ok {
		ps.FailureFlag = true
		return nil, evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, name)
	}
	srv, ok := nat.Value.(*http.Server)
	if !ok {
		ps.FailureFlag = true
		return nil, evaldo.MakeBuiltinError(ps, "Expected Go-server native value.", name)
	}
	// if native and correct native (http.Server) then try to get Handler or create new Sever Multiplexer
	if srv.Handler == nil {
		srv.Handler = http.NewServeMux()
	}
	// check also this for correct type
	mux, ok := srv.Handler.(*http.ServeMux)
	if !ok {
		ps.FailureFlag = true
		return nil, evaldo.MakeBuiltinError(ps, "Server handler is not an http.ServeMux.", name)
	}
	return mux, nil
}

var Builtins_http = map[string]*env.Builtin{

	//
	// ##### HTTP Server Functions ##### "Working with HTTP servers and requests."
	//
	// Tests:
	// equal { http-server ":8080" |type? } 'native
	// error { http-server 8080 }
	// Args:
	// * addr: String containing the server address (e.g., ":8080", "localhost:9000")
	// Returns:
	// * native Go-server object that can handle HTTP requests
	"http-server": {
		Effect: env.EffIO,
		Argsn:  1,
		// Example:
		// srv: http-server ":8080"
		// srv .Handle "/" "Hello world!"
		// ; srv .Serve   ; blocks and serves requests
		Doc: "Creates a new HTTP server that listens on the specified address with a 10-second read header timeout.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch addr := arg0.(type) {
			case env.String:
				// Create HTTP server with 10-second read header timeout for more secure default
				// TODO - we need to rename Go-server to http-server next
				mux := http.NewServeMux()
				server := &http.Server{Addr: addr.Value, Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
				return *env.NewNative(ps.Idx, server, "Go-server")
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.StringType}, "http-server")
			}
		},
	},

	// Example:
	// srv: http-server ":8080"
	// srv .Serve
	// Args:
	// * server: Native Go-server object created by http-server
	// Returns:
	// * the server object after starting listening, or error if unable to serve
	"Go-server//Serve": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Starts the HTTP server listening and serving requests on the configured address (blocking call).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch server := arg0.(type) {
			case env.Native:
				// ListenAndServe blocks until the server stops or encounters an error
				err := server.Value.(*http.Server).ListenAndServe()
				if err != nil && !errors.Is(err, http.ErrServerClosed) {
					return evaldo.MakeError(ps, err.Error())
				}
				return arg0
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server//Serve")
			}
		},
	},

	// Better option for production use
	"Go-server//Serve\\graceful": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Starts the HTTP server and handles SIGINT/SIGTERM with graceful shutdown, waiting up to timeoutSecs for in-flight requests to finish.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			srvNat, ok := arg0.(env.Native)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server//Serve\\graceful")
			}
			secObj, ok := arg1.(env.Integer)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 2, []env.Type{env.IntegerType}, "Go-server//Serve\\graceful")
			}
			srv := srvNat.Value.(*http.Server)
			// TODO -- also hanlde if this is not correct Native Type
			// create chanel for OS signals
			sigCh := make(chan os.Signal, 2)
			// connect to SIGTERM
			signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
			defer signal.Stop(sigCh)

			// create channel for errors
			errCh := make(chan error, 1)
			// run listen and serve in goroutine and send error back via error chan
			go func() {
				errCh <- srv.ListenAndServe()
			}()

			// select on error and signal channels
			select {
			// if error return with the error
			case err := <-errCh:
				if err != nil && !errors.Is(err, http.ErrServerClosed) {
					return evaldo.MakeError(ps, err.Error())
				}
				return arg0
			// if SIGTERM
			case sig := <-sigCh:
				fmt.Fprintf(os.Stderr, "[http] received %v, shutting down gracefully...\n", sig)
				timeout := time.Duration(secObj.Value) * time.Second
				if timeout <= 0 {
					timeout = 10 * time.Second
				}
				// create context with timeout
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				defer cancel()
				// shut it down, with given timeout context
				if err := srv.Shutdown(ctx); err != nil {
					fmt.Fprintf(os.Stderr, "[http] graceful shutdown error: %v\n", err)
					_ = srv.Close()
				}
				<-errCh
				return arg0
			}
		},
	},

	"Go-server//Shutdown": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Gracefully shuts down the HTTP server, waiting up to 5 seconds for in-flight requests to finish before closing listeners.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch server := arg0.(type) {
			case env.Native:
				// create context with timeout
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				// shut it down fracefully with that timeout context
				err := server.Value.(*http.Server).Shutdown(ctx)
				if err != nil {
					return evaldo.MakeError(ps, err.Error())
				}
				return arg0
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server//Shutdown")
			}
		},
	},

	"Go-server//Close": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Immediately closes the HTTP server and all active connections without waiting for in-flight requests.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch server := arg0.(type) {
			case env.Native:
				err := server.Value.(*http.Server).Close()
				if err != nil {
					return evaldo.MakeError(ps, err.Error())
				}
				return arg0
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server//Close")
			}
		},
	},

	/* "Go-server//serve\\port": {
		Argsn: 1,
		Doc:   "Listen and serve with port.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch host := arg0.(type) {
			case env.String:
				err := server.Value.(*http.Server).ListenAndServe(host.Value, nil)
				if err != nil {
					return evaldo.MakeError(ps, err.Error())
				}
				return arg0
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.StringType}, "Go-server//serve\\port")
			}

		},
	}, */

	// Example:
	// srv: http-server ":8080"
	// srv .Handle "/" "Hello World!"
	// srv .Handle "/api" fn { w req } { w .Write "API response" }
	// Args:
	// * server: Native Go-server object
	// * path: String URL path to handle (e.g., "/", "/api", "/static")
	// * handler: String (simple response), Function (w req -> response), or Native HTTP handler
	// Returns:
	// * the server object to allow method chaining
	"Go-server//Handle": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Registers an HTTP handler for a specific path pattern on the server, accepting string responses, Rye functions, or native Go handlers.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			mux, errObj := getServerMux(ps, arg0, "Go-server//Handle")
			if errObj != nil {
				return errObj
			}
			switch path := arg1.(type) {
			case env.String:
				switch handler := arg2.(type) {
				case env.String:
					// Simple string handler - just write the string as response
					mux.HandleFunc(path.Value, func(w http.ResponseWriter, r *http.Request) {
						fmt.Fprintf(w, "%s", handler.Value)
					})
					return arg0
				case env.Function:
					// Snapshot base ProgramState on owning goroutine; fork per request for concurrency safety
					basePS := ps.ForkForGoroutine()
					mux.HandleFunc(path.Value, func(w http.ResponseWriter, r *http.Request) {
						defer func() {
							if rec := recover(); rec != nil {
								fmt.Fprintf(os.Stderr, "Panic in HTTP handler: %v\n", rec)
								http.Error(w, "Internal Server Error", http.StatusInternalServerError)
							}
						}()
						reqPS := basePS.ForkForGoroutine()
						evaldo.CallFunctionArgs2(handler, reqPS, *env.NewNative(reqPS.Idx, w, "Go-server-response-writer"), *env.NewNative(reqPS.Idx, r, "Go-server-request"), nil)
						if reqPS.FailureFlag || reqPS.ErrorFlag {
							fmt.Fprintf(os.Stderr, "Error in HTTP handler: %s\n", reqPS.Res.Inspect(*reqPS.Idx))
						}
					})
					return arg0
				case env.CurriedCaller:
					basePS := ps.ForkForGoroutine()
					mux.HandleFunc(path.Value, func(w http.ResponseWriter, r *http.Request) {
						defer func() {
							if rec := recover(); rec != nil {
								fmt.Fprintf(os.Stderr, "Panic in HTTP handler: %v\n", rec)
								http.Error(w, "Internal Server Error", http.StatusInternalServerError)
							}
						}()
						reqPS := basePS.ForkForGoroutine()
						evaldo.CallCurriedCallerArgsN(handler, reqPS, *env.NewNative(reqPS.Idx, w, "Go-server-response-writer"), *env.NewNative(reqPS.Idx, r, "Go-server-request"))
						if reqPS.FailureFlag || reqPS.ErrorFlag {
							fmt.Fprintf(os.Stderr, "Error in HTTP handler: %s\n", reqPS.Res.Inspect(*reqPS.Idx))
						}
					})
					return arg0
				case env.Native:
					// Native Go HTTP handler - use directly
					mux.Handle(path.Value, handler.Value.(http.Handler))
					return arg0
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 3, []env.Type{env.StringType, env.FunctionType, env.NativeType}, "Go-server//Handle")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server//Handle")
			}
		},
	},

	//
	// ##### HTTP Response Writer Functions ##### "Writing HTTP responses and setting headers."
	//

	// Example:
	// ; Inside a handler function { w req }:
	// ; write w "Hello World!"
	// ; w .Write "Response content"
	// Args:
	// * writer: Native Go-server-response-writer object from HTTP handler
	// * content: String content to write to the HTTP response body
	// Returns:
	// * the response writer object for method chaining
	"Go-server-response-writer//Write": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Writes string, bytes, or native []byte content to the HTTP response body.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch path := arg0.(type) {
			case env.Native:
				w := path.Value.(http.ResponseWriter)
				switch content := arg1.(type) {
				case env.String:
					_, _ = io.WriteString(w, content.Value)
					return arg0
				case env.Bytes:
					_, _ = w.Write(content.Value)
					return arg0
				case env.Native:
					if b, ok := content.Value.([]byte); ok {
						_, _ = w.Write(b)
						return arg0
					}
					ps.FailureFlag = true
					return evaldo.MakeBuiltinError(ps, "Expected []byte native value.", "Go-server-response-writer//Write")
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType, env.BytesType, env.NativeType}, "Go-server-response-writer//Write")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Write")
			}
		},
	},

	"Go-server-response-writer//Set-cookie": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Sets an HTTP cookie on the response writer from a Dict (name, value, and optional path, max-age, http-only, secure, same-site).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			wNat, ok := arg0.(env.Native)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Set-cookie")
			}
			d, ok := arg1.(env.Dict)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 2, []env.Type{env.DictType}, "Go-server-response-writer//Set-cookie")
			}
			strField := func(k string) string {
				v, ok := d.Data[k]
				if !ok {
					return ""
				}
				switch s := v.(type) {
				case string:
					return s
				case env.String:
					return s.Value
				}
				return ""
			}
			boolField := func(k string) bool {
				v, ok := d.Data[k]
				if !ok {
					return false
				}
				switch b := v.(type) {
				case bool:
					return b
				case env.Boolean:
					return b.Value
				case int64:
					return b != 0
				case env.Integer:
					return b.Value != 0
				}
				return false
			}
			intField := func(k string) (int, bool) {
				v, ok := d.Data[k]
				if !ok {
					return 0, false
				}
				switch n := v.(type) {
				case int64:
					return int(n), true
				case int:
					return n, true
				case env.Integer:
					return int(n.Value), true
				}
				return 0, false
			}
			name := strField("name")
			if name == "" {
				ps.FailureFlag = true
				return evaldo.MakeBuiltinError(ps, "Cookie dict requires non-empty 'name'.", "Go-server-response-writer//Set-cookie")
			}
			c := &http.Cookie{
				Name:     name,
				Value:    strField("value"),
				Path:     strField("path"),
				HttpOnly: boolField("http-only"),
				Secure:   boolField("secure"),
			}
			if c.Path == "" {
				c.Path = "/"
			}
			if ma, ok := intField("max-age"); ok {
				c.MaxAge = ma
			}
			switch strings.ToLower(strField("same-site")) {
			case "strict":
				c.SameSite = http.SameSiteStrictMode
			case "none":
				c.SameSite = http.SameSiteNoneMode
			case "lax", "":
				c.SameSite = http.SameSiteLaxMode
			}
			http.SetCookie(wNat.Value.(http.ResponseWriter), c)
			return arg0
		},
	},

	"Go-server-response-writer//Serve-file": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Serves a local file directly using Go's http.ServeFile (handles Content-Type, Range, and conditional requests).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			wNat, ok := arg0.(env.Native)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Serve-file")
			}
			rNat, ok := arg1.(env.Native)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 2, []env.Type{env.NativeType}, "Go-server-response-writer//Serve-file")
			}
			path, ok := arg2.(env.String)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 3, []env.Type{env.StringType}, "Go-server-response-writer//Serve-file")
			}
			http.ServeFile(wNat.Value.(http.ResponseWriter), rNat.Value.(*http.Request), path.Value)
			return arg0
		},
	},

	// Example:
	// ; Inside a handler: w .Set-content-type "application/json"
	// ; Inside a handler: w .Set-content-type "text/html"
	// Args:
	// * writer: Native Go-server-response-writer object from HTTP handler
	// * contentType: String MIME type (e.g., "text/html", "application/json", "image/png")
	// Returns:
	// * the response writer object for method chaining
	"Go-server-response-writer//Set-content-type": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Sets the Content-Type header for the HTTP response, determining how the browser interprets the response data.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch path := arg0.(type) {
			case env.Native:
				switch handler := arg1.(type) {
				case env.String:
					// Set the Content-Type header in the HTTP response
					path.Value.(http.ResponseWriter).Header().Set("Content-Type", handler.Value)
					return arg0
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-response-writer//Set-content-type")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Set-content-type")
			}
		},
	},

	// Example:
	// ; Inside a handler: w .Set-header 'cache-control "no-cache"
	// ; Inside a handler: w .Set-header 'x-custom-header "custom-value"
	// Args:
	// * writer: Native Go-server-response-writer object from HTTP handler
	// * name: Word representing the header name (e.g., 'cache-control, 'x-custom-header)
	// * value: String value to set for the header
	// Returns:
	// * the response writer object for method chaining
	"Go-server-response-writer//Set-header": {
		Effect: env.EffOutput,
		Argsn:  3,
		Doc:    "Sets a custom HTTP header in the response, allowing control over caching, security, and other HTTP behaviors.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch writer := arg0.(type) {
			case env.Native:
				switch name := arg1.(type) {
				case env.Word:
					// Convert word to string for header name
					name_ := ps.Idx.GetWord(name.Index)
					switch value := arg2.(type) {
					case env.String:
						// Set the specified header with the given value
						writer.Value.(http.ResponseWriter).Header().Set(name_, value.Value)
						return arg0
					default:
						ps.FailureFlag = true
						return evaldo.MakeArgError(ps, 3, []env.Type{env.StringType}, "Go-server-response-writer//Set-header")
					}
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.WordType}, "Go-server-response-writer//Set-header")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Set-header")
			}
		},
	},

	// Example:
	// ; Inside a handler: w .Add-header 'set-cookie "a=1; Path=/; HttpOnly"
	// ; Inside a handler: w .Add-header 'vary "Accept-Encoding"
	// Args:
	// * writer: Native Go-server-response-writer object from HTTP handler
	// * name: Word representing the header name (e.g., 'set-cookie, 'vary)
	// * value: String value to add for the header
	// Returns:
	// * the response writer object for method chaining
	"Go-server-response-writer//Add-header": {
		Effect: env.EffOutput,
		Argsn:  3,
		Doc:    "Adds a custom HTTP header value in the response, preserving existing values for multi-value headers.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch writer := arg0.(type) {
			case env.Native:
				switch name := arg1.(type) {
				case env.Word:
					name_ := ps.Idx.GetWord(name.Index)
					switch value := arg2.(type) {
					case env.String:
						writer.Value.(http.ResponseWriter).Header().Add(name_, value.Value)
						return arg0
					default:
						ps.FailureFlag = true
						return evaldo.MakeArgError(ps, 3, []env.Type{env.StringType}, "Go-server-response-writer//Add-header")
					}
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.WordType}, "Go-server-response-writer//Add-header")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Add-header")
			}
		},
	},

	// Example:
	// ; Inside a handler: w .Write-header 404
	// ; Inside a handler: w .Write-header 200
	// ; Inside a handler: w .Write-header 500
	// Args:
	// * writer: Native Go-server-response-writer object from HTTP handler
	// * code: Integer HTTP status code (200=OK, 404=Not Found, 500=Internal Server Error, etc.)
	// Returns:
	// * the response writer object for method chaining
	"Go-server-response-writer//Write-header": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Sets the HTTP status code for the response (must be called before writing response body).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch w := arg0.(type) {
			case env.Native:
				switch code := arg1.(type) {
				case env.Integer:
					// Set the HTTP status code (must be done before writing body)
					w.Value.(http.ResponseWriter).WriteHeader(int(code.Value))
					return arg0
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.IntegerType}, "Go-server-response-writer//Write-header")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-response-writer//Write-header")
			}
		},
	},

	// Example:
	// ; srv: http-server ":8080"
	// ; srv .Handle-ws "/ws" fn { conn } { forever { msg: conn .Read , conn .Write "GOT: " + msg } }
	// Args:
	// * server: Native Go-server object
	// * path: String URL path to handle WebSocket connections (e.g., "/ws")
	// * handler: Function that receives a WebSocket connection object
	// Returns:
	// * the server object to allow method chaining
	"Go-server//Handle-ws": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Registers a WebSocket handler for a specific path pattern on the server, upgrading HTTP connections to WebSocket protocol.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			mux, errObj := getServerMux(ps, arg0, "Go-server//Handle-ws")
			if errObj != nil {
				return errObj
			}
			switch path := arg1.(type) {
			case env.String:
				switch handler := arg2.(type) {
				case env.Function:
					basePS := ps.ForkForGoroutine()
					mux.HandleFunc(path.Value, func(w http.ResponseWriter, r *http.Request) {
						conn, _, _, err := ws.UpgradeHTTP(r, w)
						if err != nil {
							return
						}
						go func() {
							defer conn.Close()
							defer func() {
								if rec := recover(); rec != nil {
									fmt.Fprintf(os.Stderr, "Panic in WebSocket handler: %v\n", rec)
								}
							}()
							reqPS := basePS.ForkForGoroutine()
							evaldo.CallFunctionArgs2(handler, reqPS, *env.NewNative(reqPS.Idx, conn, "Go-server-websocket"), *env.NewNative(reqPS.Idx, "asd", "Go-server-context"), nil)
						}()
					})
					return arg0
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 3, []env.Type{env.FunctionType}, "Go-server//Handle-ws")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server//Handle-ws")
			}
		},
	},

	// Example:
	// ; conn .Read  ; returns the message string received from the WebSocket client
	// Args:
	// * conn: Native Go-server-websocket connection object
	// Returns:
	// * string containing the message read from the WebSocket, or error if read fails
	"Go-server-websocket//Read": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Reads a message from a WebSocket connection, blocking until data is available or an error occurs.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch conn := arg0.(type) {
			case env.Native:
				msg, _, err := wsutil.ReadClientData(conn.Value.(io.ReadWriter))
				if err != nil {
					ps.ReturnFlag = true
					ps.FailureFlag = true
					ps.ErrorFlag = true
					return evaldo.MakeBuiltinError(ps, "Error in reading client data.", "Go-server-websocket//Read")
				}
				return env.NewString(string(msg))
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-websocket//Read")
			}
		},
	},

	// Example:
	// ; conn .Write "Hello from server"
	// Args:
	// * conn: Native Go-server-websocket connection object
	// * message: String message to send to the WebSocket client
	// Returns:
	// * the message string on success, or error if write fails
	"Go-server-websocket//Write": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Writes a message to a WebSocket connection, sending data to the connected client.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch sock := arg0.(type) {
			case env.Native:
				switch message := arg1.(type) {
				case env.String:
					err := wsutil.WriteServerMessage(sock.Value.(io.Writer), ws.OpText, []byte(message.Value))
					if err != nil {
						ps.FailureFlag = true
						return evaldo.MakeBuiltinError(ps, "Failed to write server message.", "Go-server-websocket//Write")
					}
					return arg1
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-websocket//Write")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-websocket//Write")
			}
		},
	},

	/*	"Go-server-request//form?": {
		Argsn: 2,
		Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch ctx := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					return env.String{ctx.Value.(echo.Context).FormValue(key.Value)}
				default:
					return env.NewError("second arg should be string, got %s")
				}
			default:
				return env.NewError("first arg should be echo.Context, got %s")
			}
		},
	},*/

	//
	// ##### HTTP Request Functions ##### "Extracting data from HTTP requests."
	//

	// Example:
	// ; Inside a handler with request URL "/api?name=john&age=25":
	// ; equal { req .Query? "name" } "john"
	// ; equal { req .Query? "age" } "25"
	// ; error { req .Query? "missing" }
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// * key: String name of the query parameter to retrieve
	// Returns:
	// * string value of the query parameter, or error if key is missing
	"Go-server-request//Query?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Retrieves a query parameter value from the HTTP request URL (e.g., from ?name=value&other=data).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					// Extract query parameters from the request URL
					vals, ok := req.Value.(*http.Request).URL.Query()[key.Value]
					// Check if the parameter exists and has a value
					if !ok || len(vals) == 0 || len(vals[0]) < 1 {
						ps.FailureFlag = true
						return evaldo.MakeBuiltinError(ps, "Key is missing.", "Go-server-request//query?")
					}
					// Return the first value for this parameter
					return *env.NewString(vals[0])
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-request//query?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//query?")
			}
		},
	},

	// Example:
	// ; Inside a handler: req .Header? "authorization"
	// ; Inside a handler: req .Header? "content-type"
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// * name: String header name to retrieve (e.g., "authorization", "content-type")
	// Returns:
	// * string header value (empty string if header is missing)
	"Go-server-request//Header?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Gets a header value from the HTTP request by name.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				switch name := arg1.(type) {
				case env.String:
					val := req.Value.(*http.Request).Header.Get(name.Value)
					return *env.NewString(val)
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-request//header?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//header?")
			}
		},
	},

	// Example:
	// ; Inside a handler: creds: req .Basic-auth?
	// ; user: creds |first
	// ; pass: creds |second
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// Returns:
	// * block with username and password strings when Basic Auth is present
	// * error when Basic Auth credentials are missing
	"Go-server-request//Basic-auth?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets HTTP Basic Authentication credentials from the request as [username password].",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				username, password, ok := req.Value.(*http.Request).BasicAuth()
				if !ok {
					ps.FailureFlag = true
					return evaldo.MakeBuiltinError(ps, "Basic auth credentials are missing.", "Go-server-request//basic-auth?")
				}
				pair := make([]env.Object, 2)
				pair[0] = *env.NewString(username)
				pair[1] = *env.NewString(password)
				return *env.NewBlock(*env.NewTSeries(pair))
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//basic-auth?")
			}
		},
	},

	// Example:
	// ; Inside a handler: req .Method?
	// ; equal { req .Method? } "GET"
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// Returns:
	// * string containing HTTP method (GET, POST, PUT, DELETE, ...)
	"Go-server-request//Method?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the HTTP request method.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				return *env.NewString(req.Value.(*http.Request).Method)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//method?")
			}
		},
	},

	"Go-server-request//Host?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get Host value (host or host:port) from server request. Go removes Host from Headers?, so use Host? for virtual hosting.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				return *env.NewString(req.Value.(*http.Request).Host)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//Host?")
			}
		},
	},

	"Go-server-request//Remote-addr?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get remote client address (IP:port) from server request.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				return *env.NewString(req.Value.(*http.Request).RemoteAddr)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//Remote-addr?")
			}
		},
	},

	"Go-server-request//Raw-query?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get raw URL query string (without leading '?') from server request.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				return *env.NewString(req.Value.(*http.Request).URL.RawQuery)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//Raw-query?")
			}
		},
	},

	"Go-server-request//Limit-body!": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Limits the request body to maxBytes using http.MaxBytesReader, so oversized bodies fail cleanly (e.g. HTTP 413).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			rNat, ok := arg0.(env.Native)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//Limit-body!")
			}
			wNat, ok := arg1.(env.Native)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 2, []env.Type{env.NativeType}, "Go-server-request//Limit-body!")
			}
			maxObj, ok := arg2.(env.Integer)
			if !ok {
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 3, []env.Type{env.IntegerType}, "Go-server-request//Limit-body!")
			}
			if maxObj.Value > 0 {
				r := rNat.Value.(*http.Request)
				w := wNat.Value.(http.ResponseWriter)
				r.Body = http.MaxBytesReader(w, r.Body, maxObj.Value)
			}
			return arg0
		},
	},

	"Go-server-request//Cookies?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get all cookies from server request as a Dict of name -> value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				cookies := make(map[string]any)
				for _, c := range req.Value.(*http.Request).Cookies() {
					cookies[c.Name] = c.Value
				}
				return *env.NewDict(cookies)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//Cookies?")
			}
		},
	},

	// Example:
	// ; Inside a handler: body: req .Read-body
	// ; Inside a handler: print body
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// Returns:
	// * string containing the request body
	"Go-server-request//Read-body": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Reads the HTTP request body as a string.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				data, err := io.ReadAll(req.Value.(*http.Request).Body)
				if err != nil {
					ps.FailureFlag = true
					return evaldo.MakeBuiltinError(ps, err.Error(), "Go-server-request//read-body")
				}
				return *env.NewString(string(data))
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//read-body")
			}
		},
	},

	// Example:
	// ; Inside a handler: req .Headers?
	// ; Inside a handler: req .Headers? |print
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// Returns:
	// * dict containing all request headers
	"Go-server-request//Headers?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets all HTTP request headers as a dictionary.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				headers := make(map[string]any)
				for key, values := range req.Value.(*http.Request).Header {
					if len(values) == 0 {
						headers[key] = ""
					} else if len(values) == 1 {
						headers[key] = values[0]
					} else {
						vals := make([]env.Object, len(values))
						for i, v := range values {
							vals[i] = *env.NewString(v)
						}
						headers[key] = *env.NewBlock(*env.NewTSeries(vals))
					}
				}
				return *env.NewDict(headers)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//headers?")
			}
		},
	},

	// Example:
	// ; Inside a handler: url: req .Url?
	// ; equal { url .type? } 'native
	// ; error { "not-request" .Url? }
	// Args:
	// * request: Native Go-server-request object from HTTP handler
	// Returns:
	// * native Go-server-url object containing the parsed request URL
	"Go-server-request//Url?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Extracts the URL object from an HTTP request, providing access to path, query parameters, and other URL components.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				// Extract the URL from the HTTP request
				vals := req.Value.(*http.Request).URL
				return *env.NewNative(ps.Idx, vals, "Go-server-url")
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//url?")
			}
		},
	},

	// Example:
	// ; Inside a handler with request to "/api/users/123":
	// ; url: req .Url?
	// ; equal { url .Path? } "/api/users/123"
	// ; error { "not-url" .Path? }
	// Args:
	// * url: Native Go-server-url object from request URL
	// Returns:
	// * string containing the path portion of the URL (without query parameters)
	"Go-server-url//Path?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Extracts the path component from a URL object (the part after the domain and before query parameters).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				// Extract path from URL object
				val := req.Value.(*url.URL).Path
				return *env.NewString(val)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-url//path?")
			}
		},
	},

	"Go-server-request//Cookie-val?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Get cookie value from server request.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					cookie, err := req.Value.(*http.Request).Cookie(key.Value)
					if err != nil {
						ps.FailureFlag = true
						return evaldo.MakeBuiltinError(ps, "Cookie key is missing.", "Go-server-request//cookie-val?")
					}
					return *env.NewString(cookie.Value)
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-request//cookie-val?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//cookie-val?")
			}
		},
	},

	"Go-server-request//Form?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Get form field from server request.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					r := req.Value.(*http.Request)
					err := r.ParseForm()
					if err != nil {
						return evaldo.MakeError(ps, err.Error())
					}
					val := r.FormValue(key.Value)
					if len(val) < 1 {
						ps.FailureFlag = true
						return evaldo.MakeBuiltinError(ps, "Value is missing.", "Go-server-request//form?")
					}
					return *env.NewString(val)
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-request//form?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//form?")
			}
		},
	},

	"Go-server-request//Full-form?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get full form data as Dict from server request.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				r := req.Value.(*http.Request)
				err := r.ParseForm()
				if err != nil {
					return evaldo.MakeError(ps, err.Error())
				}
				dict := make(map[string]any)
				for key, val := range r.Form {
					dict[key] = val[0]
				}
				return *env.NewDict(dict)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//full-form?")
			}
		},
	},

	"Go-server-request//Parse-multipart-form!": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Parse multipart form from server request.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				r := req.Value.(*http.Request)
				// 10 MB files max
				err := r.ParseMultipartForm(10 << 20)
				if err != nil {
					return evaldo.MakeError(ps, err.Error())
				}
				return arg0
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//parse-multipart-form!")
			}
		},
	},

	// file-handler: r.form-file "image"
	// dst: create file-handler

	"Go-server-request//Form-file?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Get form file from server request as block with reader and multipart header.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					r := req.Value.(*http.Request)
					file, handler, err := r.FormFile(key.Value)
					if err != nil {
						ps.FailureFlag = true
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Failed to read from file: '%v'", err.Error()), "Go-server-request//form-file?")
					}
					pair := make([]env.Object, 2)
					pair[0] = *env.NewNative(ps.Idx, file, "reader")
					pair[1] = *env.NewNative(ps.Idx, handler, "rye-multipart-header")
					return *env.NewBlock(*env.NewTSeries(pair))
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Go-server-request//form-file?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Go-server-request//form-file?")
			}
		},
	},

	"rye-multipart-header//Filename?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get filename from multipart header.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch req := arg0.(type) {
			case env.Native:
				r := req.Value.(*multipart.FileHeader)
				return *env.NewString(r.Filename)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "rye-multipart-header//filename?")
			}
		},
	},

	"cookie-store": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Create new cookie store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch addr := arg0.(type) {
			case env.String:
				return *env.NewNative(ps.Idx, sessions.NewCookieStore([]byte(addr.Value)), "Http-cookie-store")
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.StringType}, "new-cookie-store")
			}
		},
	},

	"Http-cookie-store//Get": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Get http cookie store.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			//fmt.Println("asdsad")
			switch store := arg0.(type) {
			case env.Native:
				switch r := arg1.(type) {
				case env.Native:
					switch name := arg2.(type) {
					case env.String:
						//fmt.Println("asdsad")
						session, err := store.Value.(*sessions.CookieStore).Get(r.Value.(*http.Request), name.Value)
						if err != nil {
							ps.FailureFlag = true
							errMsg := fmt.Sprintf("Can't get session: %v", err.Error())
							return evaldo.MakeBuiltinError(ps, errMsg, "Http-cookie-store//get")
						}
						//fmt.Println("asdsad 1")s
						return *env.NewNative(ps.Idx, session, "Http-session")
					default:
						//fmt.Println("asdsad 2")
						ps.FailureFlag = true
						return evaldo.MakeArgError(ps, 3, []env.Type{env.StringType}, "Http-cookie-store//get")
					}
				default:
					//fmt.Println("asdsad 3")
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.NativeType}, "Http-cookie-store//get")
				}
			default:
				//fmt.Println("asdsad 4")
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Http-cookie-store//get")
			}
		},
	},

	"Http-session//Set": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Set http session.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			//fmt.Println("YOYOYOYOYOYO ------------- - - -  --")
			//return env.String{"QUERY - VAL"}
			switch session := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					switch val := arg2.(type) {
					case env.String:
						//return env.NewError("XOSADOSADOA SDAS DO" + key.Value)
						session.Value.(*sessions.Session).Values[key.Value] = val.Value
						return arg0
					case env.Integer:
						session.Value.(*sessions.Session).Values[key.Value] = int(val.Value)
						return arg0
					default:
						return evaldo.MakeArgError(ps, 3, []env.Type{env.StringType, env.IntegerType}, "Http-session//set")
					}
					//return env.NewError("XOSADOSADOA SDAS DO" + key.Value)
					// return arg2 // env.String{ctx.Value.(echo.Context).QueryParam(key.Value)}
				default:
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Http-session//set")
				}
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Http-session//set")
			}
		},
	},

	"Http-session//Get": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Get http session.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			//return env.String{"QUERY - VAL"}
			switch session := arg0.(type) {
			case env.Native:
				switch key := arg1.(type) {
				case env.String:
					val := session.Value.(*sessions.Session).Values[key.Value]
					if val != nil {
						switch val2 := val.(type) {
						case int:
							return env.NewInteger(int64(val2))
						case string:
							return env.NewString(val2)
						case env.Object:
							return val2
						default:
							ps.FailureFlag = true
							return evaldo.MakeBuiltinError(ps, "Unknown type.", "Http-session//get")
						}
					} else {
						ps.FailureFlag = true
						return evaldo.MakeBuiltinError(ps, "Value is empty.", "Http-session//get")
					}
				default:
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Http-session//get")
				}
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Http-session//get")
			}
		},
	},

	"Http-session//Save": {
		Effect: env.EffOutput,
		Argsn:  3,
		Doc:    "Save http session.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch session := arg0.(type) {
			case env.Native:
				switch r := arg1.(type) {
				case env.Native:
					switch w := arg2.(type) {
					case env.Native:
						err := session.Value.(*sessions.Session).Save(r.Value.(*http.Request), w.Value.(http.ResponseWriter))
						if err != nil {
							ps.FailureFlag = true
							errMsg := fmt.Sprintf("Can't save: %v", err.Error())
							return evaldo.MakeBuiltinError(ps, errMsg, "Http-session//save")
						}
						return *env.NewInteger(1)
					default:
						return evaldo.MakeArgError(ps, 3, []env.Type{env.NativeType}, "Http-session//save")
					}
				default:
					return evaldo.MakeArgError(ps, 2, []env.Type{env.NativeType}, "Http-session//save")
				}
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Http-session//save")
			}
		},
	},

	/*	"Go-server//handle-ws--old": {
			Argsn: 3,
			Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
				switch path := arg1.(type) {
				case env.String:
					switch handler := arg2.(type) {
					case env.Function:
						http.HandleFunc(path.Value, func(w http.ResponseWriter, r *http.Request) {
							fmt.Println("NEW WSOCK")
							c, err := websocket.Accept(w, r, nil)
							fmt.Println("NEW WSOCK")
							if err != nil {
								fmt.Println("NEW WSOCK ERROR")
								env1.ReturnFlag = true
								env1.FailureFlag = true
								return // env.NewError("arg1 should be string or function")
							}
							defer c.Close(websocket.StatusInternalError, "the sky is fallingaa")
							//defer c.Close(websocket.StatusNormalClosure, "bye!")

							// ctx, cancel := context.WithTimeout(r.Context(), time.Second*10)
							//defer cancel()
							env1.FailureFlag = false
							env1.ErrorFlag = false
							env1.ReturnFlag = false
							fmt.Println("<< Call Function Args 2 >>")
							fmt.Println(c)
							// fmt.Println(ctx)
							fmt.Println("<< // Call Function Args 2 >>")
							evaldo.CallFunctionArgs2(handler, env1, *env.NewNative(env1.Idx, c, "Go-server-websocket"), *env.NewNative(env1.Idx, r.Context(), "Go-server-context"), nil)
						})
						return arg0
					default:
						env1.FailureFlag = true
						return env.NewError("arg1 should be string or function")
					}
				default:
					env1.FailureFlag = true
					return env.NewError("arg0 should be string")
				}
			},
		},

		"Go-server-websocket//read": {
			Argsn: 2,
			Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
				switch path := arg0.(type) {
				case env.Native:
					switch ctx := arg1.(type) {
					case env.Native:
						fmt.Println("BEFORE READ")
						_, msg, err := path.Value.(*websocket.Conn).Read(ctx.Value.(context.Context))
						fmt.Println("AFTER READ")
						if err != nil {
							fmt.Println(err.Error())
							fmt.Println("READ ERROR !!!!")
							env1.ReturnFlag = true
							env1.FailureFlag = true
							env1.ErrorFlag = true
							return env.NewError("arg1 should be string 211s")
						}
						// fmt.Fprintf(path.Value.(http.ResponseWriter), "%s", handler.Value)
						return env.String{string(msg)}
					default:
						env1.FailureFlag = true
						return env.NewError("arg1 should be string")
					}
				default:
					env1.FailureFlag = true
					return env.NewError("arg0 should be native")
				}
			},
		},

		"Go-server-websocket//write": {
			Argsn: 3,
			Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
				switch sock := arg0.(type) {
				case env.Native:
					switch ctx := arg1.(type) {
					case env.Native:
						switch message := arg2.(type) {
						case env.String:
							sock_ := sock.Value.(*websocket.Conn)
							ctx_ := ctx.Value.(context.Context)
							err := sock_.Write(ctx_, websocket.MessageText, []byte(message.Value))
							if err != nil {
								env1.FailureFlag = true
								return env.NewError(err.Error())
							}
							return arg1
						default:
							env1.FailureFlag = true
							return env.NewError("arg1 should be string")
						}
					default:
						env1.FailureFlag = true
						return env.NewError("arg0 should be native")
					}
				default:
					env1.FailureFlag = true
					return env.NewError("arg0 should be native")
				}
			},
		},
	*/

	// Serving static files

	"http-dir": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Create new http directory.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch addr := arg0.(type) {
			case env.Uri:
				return *env.NewNative(ps.Idx, http.Dir(addr.Path), "Go-http-dir")
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.UriType}, "http-dir")
			}
		},
	},
	"new-static-handler": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Create new static handler.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch addr := arg0.(type) {
			case env.Uri:
				return *env.NewNative(ps.Idx, http.FileServer(http.Dir(addr.Path)), "Http-handler")
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.UriType}, "new-static-handler")
			}

		},
	},
	// Example:
	// ; handler: new-static-handler %static/
	// ; stripped: handler .Strip-prefix "/static/"
	// Args:
	// * handler: Native Http-handler object (e.g., from new-static-handler)
	// * prefix: String URL prefix to strip from requests before passing to the handler
	// Returns:
	// * new Http-handler that strips the prefix from incoming request paths
	"Http-handler//Strip-prefix": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Wraps an HTTP handler to strip a URL prefix from requests, useful for serving static files from a subdirectory.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch prefix := arg1.(type) {
			case env.String:
				switch servr := arg0.(type) {
				case env.Native:
					return *env.NewNative(ps.Idx, http.StripPrefix(prefix.Value, servr.Value.(http.Handler)), "Http-handler")
				default:
					return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "Http-handler//Strip-prefix")
				}
			default:
				return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "Http-handler//Strip-prefix")
			}
		},
	},

	"https-response//Header?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Get header value from HTTP response.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch resp := arg0.(type) {
			case env.Native:
				switch headerName := arg1.(type) {
				case env.String:
					response := resp.Value.(*http.Response)
					headerValue := response.Header.Get(headerName.Value)
					return *env.NewString(headerValue)
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "https-response//Header?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "https-response//Header?")
			}
		},
	},

	// Args:
	// * response: native https-response object
	// Returns:
	// * integer containing the HTTP status code (200, 404, 500, etc.)
	"https-response//Status?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the HTTP status code from a response object.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch resp := arg0.(type) {
			case env.Native:
				response := resp.Value.(*http.Response)
				return *env.NewInteger(int64(response.StatusCode))
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "https-response//Status?")
			}
		},
	},

	// Args:
	// * response: native https-response object
	// Returns:
	// * string containing the HTTP status text (OK, Not Found, Internal Server Error, etc.)
	"https-response//Status-text?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the HTTP status text from a response object.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch resp := arg0.(type) {
			case env.Native:
				response := resp.Value.(*http.Response)
				return *env.NewString(response.Status)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "https-response//Status-text?")
			}
		},
	},

	// Args:
	// * response: native http-response object
	// * name: string containing the header name
	// Returns:
	// * string containing the header value (empty when absent)
	"http-response//Header?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Get header value from an HTTP response.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch resp := arg0.(type) {
			case env.Native:
				response, ok := resp.Value.(*http.Response)
				if !ok {
					ps.FailureFlag = true
					return evaldo.MakeBuiltinError(ps, "Expected an http-response object", "http-response//Header?")
				}
				switch headerName := arg1.(type) {
				case env.String:
					return *env.NewString(response.Header.Get(headerName.Value))
				default:
					ps.FailureFlag = true
					return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "http-response//Header?")
				}
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "http-response//Header?")
			}
		},
	},

	// Args:
	// * response: native http-response object
	// Returns:
	// * integer containing the HTTP status code (200, 404, 500, etc.)
	"http-response//Status?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the HTTP status code from an HTTP response object.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch resp := arg0.(type) {
			case env.Native:
				response, ok := resp.Value.(*http.Response)
				if !ok {
					ps.FailureFlag = true
					return evaldo.MakeBuiltinError(ps, "Expected an http-response object", "http-response//Status?")
				}
				return *env.NewInteger(int64(response.StatusCode))
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "http-response//Status?")
			}
		},
	},

	// Args:
	// * response: native http-response object
	// Returns:
	// * string containing the HTTP status text (OK, Not Found, Internal Server Error, etc.)
	"http-response//Status-text?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the HTTP status text from an HTTP response object.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch resp := arg0.(type) {
			case env.Native:
				response, ok := resp.Value.(*http.Response)
				if !ok {
					ps.FailureFlag = true
					return evaldo.MakeBuiltinError(ps, "Expected an http-response object", "http-response//Status-text?")
				}
				return *env.NewString(response.Status)
			default:
				ps.FailureFlag = true
				return evaldo.MakeArgError(ps, 1, []env.Type{env.NativeType}, "http-response//Status-text?")
			}
		},
	},
}
