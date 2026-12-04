// indexforge-host supervises a single-host cluster for constrained demo hosting.
// Shards are independent processes; only the coordinator listens publicly.
package main

import (
    "context"
    "fmt"
    "log"
    "net/http"
    "os"
    "os/exec"
    "os/signal"
    "strconv"
    "sync"
    "syscall"
    "time"
)

const binary = "/indexforge"
const generation = "/generation"

func supervise(ctx context.Context, wg *sync.WaitGroup, name string, args []string) {
    defer wg.Done()
    for ctx.Err() == nil {
        cmd := exec.CommandContext(ctx, binary, args...)
        cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
        log.Printf("starting %s", name)
        err := cmd.Run()
        if ctx.Err() != nil { return }
        log.Printf("%s exited: %v; restarting after 2s", name, err)
        select {
        case <-ctx.Done(): return
        case <-time.After(2*time.Second):
        }
    }
}

func ready(ctx context.Context, port int) error {
    client := &http.Client{Timeout:time.Second}
    deadline := time.NewTimer(90*time.Second)
    defer deadline.Stop()
    ticker := time.NewTicker(250*time.Millisecond)
    defer ticker.Stop()
    for {
        req, _ := http.NewRequestWithContext(ctx,"GET",fmt.Sprintf("http://127.0.0.1:%d/health",port),nil)
        res, err := client.Do(req)
        if err == nil {
            res.Body.Close()
            if res.StatusCode == http.StatusOK { return nil }
        }
        select {
        case <-ctx.Done(): return ctx.Err()
        case <-deadline.C: return fmt.Errorf("shard %d not ready",port)
        case <-ticker.C:
        }
    }
}

func run() error {
    ctx,cancel := signal.NotifyContext(context.Background(),syscall.SIGINT,syscall.SIGTERM)
    defer cancel()
    port := os.Getenv("PORT")
    if port == "" {port = "8080"}
    p,err := strconv.Atoi(port)
    if err != nil || p < 1024 || p > 65535 || (p >= 18100 && p <= 18103) {
        return fmt.Errorf("invalid public port")
    }
    var wg sync.WaitGroup
    defer func(){cancel();wg.Wait()}()
    for i,id := range []int{0,1,2,0} {
        address := fmt.Sprintf("127.0.0.1:%d",18100+i)
        wg.Add(1)
        go supervise(ctx,&wg,address,[]string{"shard","-dir",generation,"-id",strconv.Itoa(id),"-addr",address})
    }
    for i:=0;i<4;i++ {
        if err:=ready(ctx,18100+i);err!=nil {return err}
    }
    wg.Add(1)
    go supervise(ctx,&wg,"coordinator",[]string{"coordinator","-dir",generation,"-addr","0.0.0.0:"+port,"-routes","http://127.0.0.1:18100|http://127.0.0.1:18103,http://127.0.0.1:18101,http://127.0.0.1:18102","-timeout","2s"})
    <-ctx.Done()
    return nil
}
func main() {if err:=run();err!=nil {log.Fatal(err)}}
