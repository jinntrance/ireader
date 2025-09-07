package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/tobwithu/gowpd"
)

const (
	// 监控的目标文件路径
	targetFilePath = "/iReader/app/com.tencent.weread.eink/2.1.1.10245863_900.apk"
	// 备份文件路径（用于覆盖的源文件）
	backupFilePath = "/iReader/app/2.1.1.10245863_900.apk"

	checkInterval = 10 * time.Millisecond
	// checkInterval = 1 * time.Second
)

func main() {
	// 初始化MTP库
	if err := gowpd.Init(); err != nil {
		fmt.Printf("初始化失败: %v\n", err)
		return
	}
	defer gowpd.Destroy()

	// 获取MTP设备数量
	deviceCount := gowpd.GetDeviceCount()
	if deviceCount == 0 {
		fmt.Println("未找到MTP设备")
		return
	}

	// 选择第一个设备（索引0）
	device, err := gowpd.ChooseDevice(0)
	if err != nil {
		fmt.Printf("选择设备失败: %v\n", err)
		return
	}
	defer device.Release()

	fmt.Println("开始监控文件...")
	fmt.Printf("监控文件: %s\n", targetFilePath)
	fmt.Printf("备份文件: %s\n", backupFilePath)

	// 主监控循环
	for {
		// 检查目标文件是否存在
		targetObj := device.FindObject(targetFilePath)
		if targetObj != nil {
			fmt.Printf("检测到文件: %s\n", targetFilePath)
			// 获取备份文件
			backupObj := device.FindObject(backupFilePath)
			if backupObj == nil {
				fmt.Printf("备份文件不存在: %s\n", backupFilePath)
			} else {
				// 获取目标文件所在目录
				targetDir := filepath.Dir(targetFilePath)
				targetParentObj := device.FindObject(targetDir)
				if targetParentObj == nil {
					fmt.Printf("目标目录不存在: %s\n", targetDir)
				} else {
					// 删除现有目标文件
					if err := device.Delete(targetObj.Id); err != nil {
						fmt.Printf("删除文件失败: %v\n", err)
					} else {
						fmt.Println("已删除旧文件")

						// 复制备份文件到目标位置
						if device.CanCopy {
							// 使用设备内复制（更快）
							if err := device.Copy(targetParentObj.Id, backupObj.Id); err != nil {
								fmt.Printf("设备内复制失败: %v\n", err)
							} else {
								fmt.Println("已使用设备内复制覆盖文件,退出监控....")
							}
						} else {
							// 通过电脑中转复制
							reader, err := device.GetReader(backupObj.Id)
							if err != nil {
								fmt.Printf("创建读取器失败: %v\n", err)
							} else {
								defer reader.Close()

								if _, err := device.CopyObjectToDevice(
									targetParentObj.Id,
									reader,
									backupObj,
								); err != nil {
									fmt.Printf("文件复制失败: %v\n", err)
								} else {
									fmt.Println("已通过中转复制覆盖文件")
								}
							}
						}
						return
					}
				}
			}
		} else {
			fmt.Println("文件不存在，等待下次检查")
		}
		time.Sleep(checkInterval)
	}
}
