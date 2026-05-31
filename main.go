package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"ireader/wpd"
)

const (
	// 监控的目标文件路径
	targetFilePath = "/iReader/app/com.tencent.weread.eink/2.1.1.10245863_900.apk"
	// 备份文件路径（用于覆盖的源文件）
	backupFilePath = "/iReader/app/2.1.1.10245863_900.apk"
	//电脑端的路径
	PCFilePath = "/Users/joseph/Downloads/2.1.1.10245863_900.apk"

	checkInterval = 10 * time.Millisecond
	// checkInterval = 1 * time.Second
)

func main() {
	// 初始化MTP库
	if err := wpd.Init(); err != nil {
		fmt.Printf("初始化失败: %v\n", err)
		return
	}
	defer wpd.Destroy()

	// 获取MTP设备数量
	deviceCount := wpd.GetDeviceCount()
	if deviceCount == 0 {
		fmt.Println("未找到MTP设备")
		return
	}

	// 选择第一个设备（索引0）
	device, err := wpd.ChooseDevice(0)
	if err != nil {
		fmt.Printf("选择设备失败: %v\n", err)
		return
	}
	defer device.Release()

	// 预先列出目标目录下的文件
	targetDir := filepath.Dir("/iReader/app/")
	fmt.Printf("设备连接成功！正在预先列出目标目录 [%s] 下的文件...\n", targetDir)
	files, err := wpd.ListDirectory(device, targetDir)
	if err != nil {
		fmt.Printf("获取目录列表失败: %v\n", err)
	} else {
		fmt.Printf("目录 %s 下共有 %d 个文件/文件夹:\n", targetDir, len(files))
		for _, f := range files {
			typeStr := "文件"
			if f.IsDir {
				typeStr = "目录"
			}
			fmt.Printf("  - [%s] %s (大小: %d 字节, ID: %s)\n", typeStr, f.Name, f.Size, f.Id)
		}
	}

	fmt.Println("开始监控文件...")
	fmt.Printf("监控文件: %s\n", targetFilePath)
	fmt.Printf("备份文件: %s\n", backupFilePath)

	backupObj := device.FindObject(backupFilePath)
	if backupObj == nil {
		fmt.Printf("设备上备份文件不存在: %s\n", backupFilePath)
		// 尝试从电脑端 PCFilePath 获取信息构建 backupObj
		pcFileInfo, err := os.Stat(PCFilePath)
		if err != nil {
			fmt.Printf("无法获取电脑端文件 [%s] 的信息: %v\n", PCFilePath, err)
		} else {
			backupObj = &wpd.Object{
				Id:    "", // 空表示在设备上没有该文件
				Name:  filepath.Base(PCFilePath),
				Size:  pcFileInfo.Size(),
				IsDir: false,
			}
			fmt.Printf("已成功加载电脑端文件作为备份参考: %s (大小: %d 字节)\n", PCFilePath, backupObj.Size)
		}
	} else {
		// 即使设备上有备份文件，我们也检查电脑端文件以作对比
		pcFileInfo, err := os.Stat(PCFilePath)
		if err == nil {
			fmt.Printf("已找到电脑端文件: %s (大小: %d 字节), 设备端备份文件大小: %d 字节\n", PCFilePath, pcFileInfo.Size(), backupObj.Size)
		}
	}

	// 主监控循环
	for {
		// 检查目标文件是否存在
		targetObj := device.FindObject(targetFilePath)
		if targetObj != nil {
			if backupObj == nil {
				fmt.Println("警告: 备份文件不存在，无法进行对比覆盖。")
			} else if targetObj.Size == backupObj.Size {
				fmt.Printf("检测到相同版本的目标文件，继续保持监控...\n")
			} else {
				fmt.Printf("检测到不同版本的目标文件 (当前大小: %d bytes, 备份大小: %d bytes)\n", targetObj.Size, backupObj.Size)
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
						if device.CanCopy && backupObj.Id != "" {
							// 使用设备内复制（更快）
							if err := device.Copy(targetParentObj.Id, backupObj.Id); err != nil {
								fmt.Printf("设备内复制失败: %v\n", err)
							} else {
								fmt.Println("已使用设备内复制覆盖文件，继续保持监控...")
							}
						} else {
							// 通过电脑中转复制，直接使用电脑上的 PCFilePath 减少复制过程
							file, err := os.Open(PCFilePath)
							if err != nil {
								fmt.Printf("打开电脑端文件失败: %v\n", err)
							} else {
								_, err := device.CopyObjectToDevice(
									targetParentObj.Id,
									file,
									backupObj,
								)
								file.Close() // 显式关闭，避免在无限循环中句柄泄露

								if err != nil {
									fmt.Printf("文件中转复制失败: %v\n", err)
								} else {
									fmt.Println("已直接使用电脑端文件覆盖目标文件，继续保持监控...")
								}
							}
						}
					}
				}
			}
		}
		time.Sleep(checkInterval)
	}
}
